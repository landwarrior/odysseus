package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// copyTables は、SQLite から写すテーブルです。外部キーの参照先が先に来る順に並べます。
// テーブルを足すマイグレーションを書いたら、ここにも足します（忘れるとテストが失敗します）。
var copyTables = []string{
	"person",
	"role",
	"process",
	"holiday",
	"person_rate",
	"project",
	"project_manager",
	"project_process",
	"project_task",
	"process_allocation",
	"task_allocation",
	"assignment",
	"time_entry",
}

// seedTables は、初回起動が自動で中身を入れるテーブルです。
var seedTables = map[string]bool{"person": true, "role": true, "process": true}

// retiredVersions は、001_init にまとめて sql フォルダから消したマイグレーションです。
// まとめる前から使っているデータベースには適用済みとして残るので、新しい版のものと区別します。
// 003_person_is_manager は、002_project_manager に入れる前の開発中だけに使った名前です。
var retiredVersions = map[string]bool{
	"002_person_theme":                    true,
	"003_project_task":                    true,
	"004_holiday":                         true,
	"005_process_color":                   true,
	"006_process_color_extra":             true,
	"007_time_entry_task":                 true,
	"008_task_remarks":                    true,
	"009_person_rate_monthly":             true,
	"010_drop_assignment_planned_minutes": true,
	"011_assignment_rate_kind":            true,
	"012_person_rate_zero":                true,
	"013_process_allocation":              true,
	"003_person_is_manager":               true,
}

// ErrNotEmpty は、写し先にすでに利用中のデータがあるときのエラーです。
var ErrNotEmpty = errors.New("移行先のデータベースには、すでにデータがあります")

// TableCount は、写したテーブルの名前と行数です。
type TableCount struct {
	Table string
	Rows  int64
}

// CopyResult は CopyFromSQLite の結果です。
// ReplacedSeed は、写し先が初回起動で作った管理者などを消して置き換えたときに真です。
type CopyResult struct {
	Tables       []TableCount
	ReplacedSeed bool
}

// CopyFromSQLite は path の SQLite ファイルの中身を、すべて dst へ写します。
// path のファイルは読むだけで、変更しません。古い版で作ったファイルも写せます。
// dst が空か、初回起動しただけの状態でなければ、ErrNotEmpty を返して何も変えません。
// 途中で失敗したときも、dst のデータは元のままです。
func CopyFromSQLite(ctx context.Context, path string, dst *DB) (CopyResult, error) {
	src, closeSrc, err := openSQLiteCopy(ctx, path)
	if err != nil {
		return CopyResult{}, err
	}
	defer closeSrc()
	if err := Migrate(ctx, dst); err != nil {
		return CopyResult{}, err
	}

	tx, err := dst.Begin(ctx)
	if err != nil {
		return CopyResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if tx.Driver() == "postgres" {
		// 確かめてから書き終えるまでに、動いている Odysseus が書き込めないようにします。
		if _, err := tx.Exec(ctx, "LOCK TABLE "+strings.Join(copyTables, ", ")+" IN ACCESS EXCLUSIVE MODE"); err != nil {
			return CopyResult{}, err
		}
	}
	var result CopyResult
	if result.ReplacedSeed, err = clearSeed(ctx, tx); err != nil {
		return CopyResult{}, err
	}
	for _, table := range copyTables {
		n, err := copyTable(ctx, src, tx, table)
		if err != nil {
			return CopyResult{}, fmt.Errorf("テーブル %s を写せません: %w", table, err)
		}
		result.Tables = append(result.Tables, TableCount{Table: table, Rows: n})
	}
	if err := tx.Commit(); err != nil {
		return CopyResult{}, err
	}
	return result, nil
}

// openSQLiteCopy は path の写しを一時フォルダに作り、最新のテーブル定義にして開きます。
// 使い終わったら、返した関数で閉じて一時フォルダを消します。
func openSQLiteCopy(ctx context.Context, path string) (_ *DB, _ func(), err error) {
	if _, err := os.Stat(path); err != nil {
		return nil, nil, fmt.Errorf("移行元のファイルを開けません: %w", err)
	}
	// 正しく止めると -wal は消えます。残っていれば、本体のファイルだけでは中身が欠けます。
	if _, err := os.Stat(path + "-wal"); err == nil {
		return nil, nil, fmt.Errorf("移行元の Odysseus が動いているか、途中で強制終了しています（%s があります）。起動して Ctrl+C などで止めてから、やり直してください", path+"-wal")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "odysseus-migrate-")
	if err != nil {
		return nil, nil, err
	}
	var database *DB
	closeAll := func() {
		if database != nil {
			database.SQL.Close()
		}
		_ = os.RemoveAll(dir)
	}
	defer func() {
		if err != nil {
			closeAll()
		}
	}()
	copied := filepath.Join(dir, "odysseus.db")
	if err := copyFile(path, copied); err != nil {
		return nil, nil, fmt.Errorf("移行元のファイルを読めません: %w", err)
	}
	if database, err = Open("sqlite", copied); err != nil {
		return nil, nil, fmt.Errorf("移行元を SQLite として開けません: %w", err)
	}
	if err := checkVersions(ctx, database); err != nil {
		return nil, nil, err
	}
	if err := Migrate(ctx, database); err != nil {
		return nil, nil, fmt.Errorf("移行元を今の版に合わせられません: %w", err)
	}
	return database, closeAll, nil
}

// copyFile は from のファイルを to に写します。
func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// checkVersions は database が Odysseus のもので、このプログラムより新しくないことを確かめます。
func checkVersions(ctx context.Context, database *DB) error {
	rows, err := database.Query(ctx, `SELECT version FROM schema_migration`)
	if err != nil {
		return fmt.Errorf("移行元は Odysseus のデータベースではありません: %w", err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return err
		}
		if _, err := fs.Stat(migrationFS, "sql/"+version+".sql"); err != nil && !retiredVersions[version] {
			return fmt.Errorf("移行元は、新しい版の Odysseus で作られています（%s）。同じ版以降の Odysseus で移行してください", version)
		}
		found = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		return errors.New("移行元は Odysseus のデータベースではありません")
	}
	return nil
}

// clearSeed は、写し先が空なら何もせず false を返します。
// 初回起動しただけなら、自動で作られた管理者・役割・工程を消して true を返します。
// それ以外は ErrNotEmpty です。
//
// 初回起動しただけかどうかは、人材が、一度もパスワードを変えていない admin 1人だけであることで見分けます。
// パスワードを変えるまでほかの画面は使えないので、利用者が登録したデータはまだありません。
// 仮パスワードは管理者があとから設定し直せるので、must_change_password だけでは見分けられません。
// session_version はパスワードを変えるたびに増えて戻らないので、0 であることも確かめます。
// ログアウトでも増えるため、パスワードを変えずにログアウトしたときも、安全側に倒して止めます。
func clearSeed(ctx context.Context, tx *Tx) (bool, error) {
	seeded := false
	for _, table := range copyTables {
		var n int64
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 && !seedTables[table] {
			return false, ErrNotEmpty
		}
		seeded = seeded || n > 0
	}
	if !seeded {
		return false, nil
	}
	var people, fresh int64
	if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN code = 'admin' AND must_change_password = 1 AND session_version = 0 THEN 1 ELSE 0 END), 0) FROM person`).Scan(&people, &fresh); err != nil {
		return false, err
	}
	if people != 1 || fresh != 1 {
		return false, ErrNotEmpty
	}
	for table := range seedTables {
		if _, err := tx.Exec(ctx, "DELETE FROM "+table); err != nil {
			return false, err
		}
	}
	return true, nil
}

// copyTable は src の table の全行を tx に登録し、行数を返します。
// 登録後の件数が読んだ件数と違えばエラーにします。
func copyTable(ctx context.Context, src *DB, tx *Tx, table string) (int64, error) {
	rows, err := src.Query(ctx, "SELECT * FROM "+table)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	insert := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table,
		strings.Join(columns, ", "), strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", "))
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	var read int64
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, insert, values...); err != nil {
			return 0, err
		}
		read++
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var written int64
	if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+table).Scan(&written); err != nil {
		return 0, err
	}
	if written != read {
		return 0, fmt.Errorf("件数が合いません（移行元 %d 件、移行先 %d 件）", read, written)
	}
	return read, nil
}
