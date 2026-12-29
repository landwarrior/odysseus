package db

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const seedSQL = `
INSERT INTO person (id, code, name, password_hash, is_admin, active, must_change_password, created_at, updated_at) VALUES ('seed', 'admin', '管理者', 'h', 1, 1, 1, 't', 't');
INSERT INTO role (id, name, sort_order, active, created_at, updated_at) VALUES ('seed-r', 'PG', 10, 1, 't', 't');
INSERT INTO process (id, name, sort_order, active, created_at, updated_at) VALUES ('seed-p', '製造', 10, 1, 't', 't');
`

// sourceSQL は全テーブルに1件以上を入れます。NULL、0 円、32 ビットを超える金額、改行と引用符を含みます。
const sourceSQL = `
INSERT INTO person (id, code, name, password_hash, is_admin, is_manager, active, must_change_password, theme, language, session_version, remarks, created_at, updated_at) VALUES ('p1', 'admin', '山田 太郎', 'hash', 1, 1, 1, 0, 'dark', 'en', 7, '改行' || char(10) || '''引用符'' ? $1', 't', 't');
INSERT INTO role (id, name, sort_order, active, created_at, updated_at) VALUES ('r1', 'PG', 10, 1, 't', 't');
INSERT INTO process (id, name, sort_order, active, created_at, updated_at) VALUES ('c1', '製造', 10, 1, 't', 't');
INSERT INTO holiday (date, name, created_at, updated_at) VALUES ('2026-01-01', '元日', 't', 't');
INSERT INTO person_rate (id, person_id, role_id, from_date, hourly_yen, monthly_yen, created_at, updated_at) VALUES ('pr1', 'p1', 'r1', '2026-01-01', 0, NULL, 't', 't');
INSERT INTO project (id, code, name, order_amount, start_date, end_date, status, created_at, updated_at) VALUES ('j1', 'P-1', '案件', 9000000000, '2026-01-01', NULL, 'active', 't', 't');
INSERT INTO project_manager (project_id, person_id, created_at) VALUES ('j1', 'p1', 't');
INSERT INTO project_process (id, project_id, process_id, planned_minutes, created_at, updated_at) VALUES ('pp1', 'j1', 'c1', 480, 't', 't');
INSERT INTO project_task (id, project_process_id, name, sort_order, planned_minutes, created_at, updated_at) VALUES ('t1', 'pp1', 'タスク', 1, 480, 't', 't');
INSERT INTO process_allocation (project_process_id, year_month, decade, planned_minutes, created_at, updated_at) VALUES ('pp1', '2026-01', 1, 480, 't', 't');
INSERT INTO task_allocation (task_id, year_month, decade, planned_minutes, created_at, updated_at) VALUES ('t1', '2026-01', 1, 480, 't', 't');
INSERT INTO assignment (id, project_process_id, person_id, role_id, start_date, end_date, planned_cost_yen, created_at, updated_at) VALUES ('a1', 'pp1', 'p1', 'r1', '2026-01-01', '2026-01-31', 0, 't', 't');
INSERT INTO time_entry (id, assignment_id, task_id, work_date, minutes, created_at, updated_at) VALUES ('e1', 'a1', 't1', '2026-01-05', 60, 't', 't');
INSERT INTO time_entry (id, assignment_id, task_id, work_date, minutes, created_at, updated_at) VALUES ('e2', 'a1', NULL, '2026-01-05', 30, 't', 't');
`

func execAll(t *testing.T, database *DB, body string) {
	t.Helper()
	for _, stmt := range strings.Split(strings.TrimSpace(body), ";\n") {
		// 値の中の ? を Rebind に変えられないよう、接続を直接使います。
		if _, err := database.SQL.Exec(strings.TrimSuffix(stmt, ";")); err != nil {
			t.Fatalf("%v\n%s", err, stmt)
		}
	}
}

func openSQLite(t *testing.T, path string) *DB {
	t.Helper()
	database, err := Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.SQL.Close() })
	return database
}

func newSQLite(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "odysseus.db")
	database := openSQLite(t, path)
	if err := Migrate(context.Background(), database); err != nil {
		t.Fatal(err)
	}
	return database, path
}

// newSource は sourceSQL の入った、停止済みの SQLite ファイルを作ってパスを返します。
func newSource(t *testing.T) string {
	t.Helper()
	database, path := newSQLite(t)
	execAll(t, database, sourceSQL)
	if err := database.SQL.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// dump は copyTables の全行を、比べられる文字列にします。
func dump(t *testing.T, database *DB) string {
	t.Helper()
	var out []string
	for _, table := range copyTables {
		rows, err := database.Query(context.Background(), "SELECT * FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			targets := make([]any, len(columns))
			for i := range values {
				targets[i] = &values[i]
			}
			if err := rows.Scan(targets...); err != nil {
				t.Fatal(err)
			}
			line := table
			for i, c := range columns {
				line += fmt.Sprintf(" %s=%#v", c, values[i])
			}
			out = append(out, line)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

// checkCopy は path を dst に写し、全行が同じで、元のファイルが変わらないことを確かめます。
func checkCopy(t *testing.T, path string, dst *DB, wantReplaced bool) {
	t.Helper()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CopyFromSQLite(context.Background(), path, dst)
	if err != nil {
		t.Fatal(err)
	}
	if result.ReplacedSeed != wantReplaced {
		t.Errorf("ReplacedSeed = %v", result.ReplacedSeed)
	}
	for _, c := range result.Tables {
		if c.Rows == 0 {
			t.Errorf("%s が 0 件です。sourceSQL に足してください", c.Table)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("移行元のファイルが変わりました")
	}
	src := openSQLite(t, path)
	want := dump(t, src)
	src.SQL.Close()
	if got := dump(t, dst); got != want {
		t.Errorf("中身が違います\n got: %s\nwant: %s", got, want)
	}
}

func TestCopyTablesCoverSchema(t *testing.T) {
	database, _ := newSQLite(t)
	rows, err := database.Query(context.Background(), `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migration'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	want := slices.Clone(copyTables)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("copyTables とテーブル定義が違います\n定義: %v\n一覧: %v", got, want)
	}
}

func TestCopyIntoEmpty(t *testing.T) {
	path := newSource(t)
	dst := openSQLite(t, filepath.Join(t.TempDir(), "dst.db"))
	checkCopy(t, path, dst, false)
	if _, err := CopyFromSQLite(context.Background(), path, dst); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("2回目: %v", err)
	}
}

// TestCopyAcceptsRetiredVersions は、001_init にまとめる前から使っているファイルも写せることを確かめます。
func TestCopyAcceptsRetiredVersions(t *testing.T) {
	path := newSource(t)
	source := openSQLite(t, path)
	for version := range retiredVersions {
		execAll(t, source, "INSERT INTO schema_migration (version, applied_at) VALUES ('"+version+"', 't')")
	}
	if err := source.SQL.Close(); err != nil {
		t.Fatal(err)
	}
	dst, _ := newSQLite(t)
	checkCopy(t, path, dst, false)
}

func TestCopyReplacesOnlyUntouchedSeed(t *testing.T) {
	path := newSource(t)
	dst, _ := newSQLite(t)
	execAll(t, dst, seedSQL)
	checkCopy(t, path, dst, true)

	for name, change := range map[string]string{
		"パスワードを変えた": "UPDATE person SET must_change_password = 0, session_version = 1;\n",
		// 自分に仮パスワードを設定し直すと、must_change_password は 1 に戻ります。
		"仮パスワードを設定し直した": "UPDATE person SET must_change_password = 1, session_version = 2;\nUPDATE role SET name = '編集した役割';\n",
	} {
		t.Run(name, func(t *testing.T) {
			used, _ := newSQLite(t)
			execAll(t, used, seedSQL+change)
			before := dump(t, used)
			if _, err := CopyFromSQLite(context.Background(), path, used); !errors.Is(err, ErrNotEmpty) {
				t.Fatalf("利用中の移行先: %v", err)
			}
			if dump(t, used) != before {
				t.Fatal("止めたのに移行先が変わりました")
			}
		})
	}
}

func TestCopyRollsBackOnFailure(t *testing.T) {
	database, path := newSQLite(t)
	execAll(t, database, sourceSQL)
	// 最後に写す time_entry だけを、参照先の無い壊れた行にします。
	execAll(t, database, "PRAGMA foreign_keys = OFF;\nUPDATE time_entry SET assignment_id = 'none' WHERE id = 'e2';\n")
	database.SQL.Close()
	dst, _ := newSQLite(t)
	execAll(t, dst, seedSQL)
	before := dump(t, dst)
	if _, err := CopyFromSQLite(context.Background(), path, dst); err == nil {
		t.Fatal("壊れたデータを写せてしまいました")
	}
	if dump(t, dst) != before {
		t.Fatal("失敗したのに移行先が変わりました")
	}
}

func TestCopyRejectsBadSource(t *testing.T) {
	dst, _ := newSQLite(t)
	dir := t.TempDir()
	text := filepath.Join(dir, "text.db")
	if err := os.WriteFile(text, []byte(strings.Repeat("これは SQLite ではありません", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.db")
	o := openSQLite(t, other)
	execAll(t, o, "CREATE TABLE x (id TEXT);\n")
	o.SQL.Close()
	newer := newSource(t)
	n := openSQLite(t, newer)
	execAll(t, n, "INSERT INTO schema_migration (version, applied_at) VALUES ('999_future', 't');\n")
	n.SQL.Close()
	_, running := newSQLite(t) // 開いたままなので -wal がある
	for name, path := range map[string]string{
		"無いファイル": filepath.Join(dir, "none.db"), "SQLite でない": text,
		"別のデータベース": other, "新しい版": newer, "動いている": running,
	} {
		if _, err := CopyFromSQLite(context.Background(), path, dst); err == nil {
			t.Errorf("%s: エラーになりません", name)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
}

func TestCopyIntoPostgres(t *testing.T) {
	dsn := os.Getenv("ODYSSEUS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("ODYSSEUS_TEST_POSTGRES_DSN が無いため PostgreSQL テストを飛ばします")
	}
	dst, err := Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dst.SQL.Close() })
	path := newSource(t)
	checkCopy(t, path, dst, false) // 空でなければ、ここで何も変えずに失敗する
	t.Cleanup(func() {
		for _, table := range slices.Backward(copyTables) {
			if _, err := dst.Exec(context.Background(), "DELETE FROM "+table); err != nil {
				t.Error(err)
			}
		}
	})
	if _, err := CopyFromSQLite(context.Background(), path, dst); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("2回目: %v", err)
	}
}
