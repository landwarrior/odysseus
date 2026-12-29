package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"odysseus/internal/config"
	"odysseus/internal/db"
)

// runCommand は args（プログラム名より後ろの引数）に合うサブコマンドを実行します。
// 知らない引数はエラーにします。打ち間違えたままサーバが起動すると、移行先に初期データが入るためです。
func runCommand(args []string) error {
	if args[0] != "migrate-data" {
		return fmt.Errorf("知らない引数です: %s（使えるのは migrate-data だけです。引数なしでサーバを起動します）", args[0])
	}
	flags := flag.NewFlagSet("migrate-data", flag.ContinueOnError)
	from := flags.String("from", "", "移行元の SQLite ファイル（例: data/odysseus.db）")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *from == "" || flags.NArg() > 0 {
		return errors.New("使い方: odysseus migrate-data --from data/odysseus.db")
	}
	cfg, err := config.Load(appDir())
	if err != nil {
		return err
	}
	return migrateData(context.Background(), cfg, *from)
}

// migrateData は from の SQLite ファイルの中身を、cfg が指す PostgreSQL へ写します。
func migrateData(ctx context.Context, cfg config.Config, from string) error {
	if cfg.Driver != "postgres" {
		return errors.New("移行先の PostgreSQL を ODYSSEUS_DB_DRIVER=postgres と ODYSSEUS_DB_DSN で指定してください")
	}
	database, err := db.Open(cfg.Driver, cfg.DSN)
	if err != nil {
		return err
	}
	defer database.SQL.Close()
	log.Printf("%s を PostgreSQL へ移しています", from)
	result, err := db.CopyFromSQLite(ctx, from, database)
	if errors.Is(err, db.ErrNotEmpty) {
		return fmt.Errorf("%w。上書きはしません。何も変更していません", err)
	}
	if err != nil {
		return fmt.Errorf("移行できませんでした。移行先のデータは変えていません: %w", err)
	}
	for _, c := range result.Tables {
		log.Printf("  %-20s %d 件", c.Table, c.Rows)
	}
	if result.ReplacedSeed {
		// 移行先の初回起動が作ったパスワードは、もう使えません。
		if err := os.Remove(filepath.Join(cfg.DataDir, "initial-admin.txt")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("使えなくなった initial-admin.txt を消せませんでした: %v", err)
		}
	}
	log.Printf("移行が終わりました。ログインには、移行元と同じユーザーコードとパスワードを使います。")
	return nil
}
