package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenEmptyDoesNothing(t *testing.T) {
	l, err := Open(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if l != nil {
		t.Fatal("空の出力先では Logger を作らない")
	}
	l.Write(Event{Action: "login"})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteJSONLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	l, err := Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	l.Write(Event{Result: "ok", Action: "login", Actor: "admin", Addr: "127.0.0.1"})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got Event
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("JSON ではない: %s", body)
	}
	if got.Action != "login" || got.Actor != "admin" || got.Result != "ok" {
		t.Fatalf("内容が違う: %+v", got)
	}
	if got.Time == "" {
		t.Fatal("時刻が無い")
	}
	if strings.Contains(string(body), "password") {
		t.Fatal("パスワードらしい文字が入っている")
	}
}

func TestRelativePathUsesBaseDir(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir, "logs/audit.log")
	if err != nil {
		t.Fatal(err)
	}
	l.Write(Event{Action: "logout", Result: "ok"})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "logs", "audit.log")); err != nil {
		t.Fatal(err)
	}
}

func TestRotateKeepsGenerations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	l, err := Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	l.limit = 80
	l.keep = 2
	for i := 0; i < 8; i++ {
		l.Write(Event{Action: "login", Actor: "admin", Detail: strings.Repeat("x", 20)})
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("現行ファイルが無い")
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("1世代目が無い")
	}
	if _, err := os.Stat(path + ".2"); err != nil {
		t.Fatal("2世代目が無い")
	}
	if _, err := os.Stat(path + ".3"); err == nil {
		t.Fatal("残す世代を超えている")
	}
}

func TestOpenMissingParentCreatesDir(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir, filepath.Join("nested", "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRotateRenameFailureKeepsGenerations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	l, err := Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	l.limit = 80
	l.keep = 2
	for i := 0; i < 8; i++ {
		l.Write(Event{Action: "login", Actor: "admin", Detail: strings.Repeat("x", 20)})
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("準備として1世代目が必要です")
	}
	if _, err := os.Stat(path + ".2"); err != nil {
		t.Fatal("準備として2世代目が必要です")
	}
	before1, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	before2, err := os.ReadFile(path + ".2")
	if err != nil {
		t.Fatal(err)
	}
	l.rename = func(oldpath, newpath string) error {
		if oldpath == path {
			return os.ErrPermission
		}
		return os.Rename(oldpath, newpath)
	}
	for i := 0; i < 5; i++ {
		l.Write(Event{Action: "login", Actor: "admin", Detail: "keep-going"})
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	after1, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal("改名失敗後に .1 が消えた")
	}
	after2, err := os.ReadFile(path + ".2")
	if err != nil {
		t.Fatal("改名失敗後に .2 が消えた")
	}
	if string(after1) != string(before1) || string(after2) != string(before2) {
		t.Fatal("改名失敗後に古い世代が変わった")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "keep-going") {
		t.Fatal("改名に失敗しても現行ファイルへ書き続けるべきです")
	}
}

func TestRotateGenerationRenameFailureKeepsOtherGenerations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	l, err := Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	l.limit = 80
	l.keep = 5
	for i := 0; i < 20; i++ {
		l.Write(Event{Action: "login", Actor: "admin", Detail: strings.Repeat("x", 20)})
	}
	for i := 1; i <= 5; i++ {
		if _, err := os.Stat(fmt.Sprintf("%s.%d", path, i)); err != nil {
			t.Fatalf("準備として .%d が必要です", i)
		}
	}
	before1, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	l.rename = func(oldpath, newpath string) error {
		if oldpath == path+".1" {
			return os.ErrPermission
		}
		return os.Rename(oldpath, newpath)
	}
	for i := 0; i < 4; i++ {
		l.Write(Event{Action: "login", Actor: "admin", Detail: "keep-going"})
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	after1, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(".1 の改名失敗後に .1 が消えた")
	}
	if string(after1) != string(before1) {
		t.Fatal(".1 の中身が変わった")
	}
	for i := 2; i <= 4; i++ {
		if _, err := os.Stat(fmt.Sprintf("%s.%d", path, i)); err != nil {
			t.Fatalf(".1 の改名失敗が続くと .%d まで消えてはいけない", i)
		}
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "keep-going") {
		t.Fatal("世代の改名に失敗しても現行ファイルへ書き続けるべきです")
	}
}

func TestWriteReopensMissingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	l, err := Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.file.Close(); err != nil {
		t.Fatal(err)
	}
	l.file = nil
	l.Write(Event{Action: "logout", Result: "ok", Actor: "admin"})
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"action":"logout"`) {
		t.Fatalf("開き直して書けていない: %s", body)
	}
}
