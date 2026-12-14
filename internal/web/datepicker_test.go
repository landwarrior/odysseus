package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"odysseus/internal/i18n"
)

// 日付は区切りや 0 埋めの違いを受け、YYYY-MM-DD に揃える。
func TestNormalizeDateLenient(t *testing.T) {
	texts, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	loc := texts.Default()
	for in, want := range map[string]string{
		"2026-04-01": "2026-04-01",
		"2026/4/1":   "2026-04-01",
		"2026.04.01": "2026-04-01",
		" 2026-4-9 ": "2026-04-09",
	} {
		got, msg := normalizeDate(loc, in, true)
		if got != want || msg != "" {
			t.Errorf("%q: got %q %q", in, got, msg)
		}
	}
	for _, bad := range []string{"2026-02-30", "2026-13-01", "abc", "04/01/2026"} {
		if _, msg := normalizeDate(loc, bad, true); msg == "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

// 日付と年月はブラウザ標準の入力欄を使わない。表示がブラウザの言語に固定され、画面の言語で出せないため。
func TestTemplatesUseDatePicker(t *testing.T) {
	files, err := filepath.Glob("templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	pickers := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		for _, native := range []string{`type="date"`, `type="month"`, `type="datetime-local"`, `type="week"`} {
			if strings.Contains(body, native) {
				t.Errorf("%s uses %s; use data-picker instead", file, native)
			}
		}
		pickers += strings.Count(body, `data-picker="`)
	}
	if pickers < 15 {
		t.Errorf("data-picker inputs = %d", pickers)
	}
}
