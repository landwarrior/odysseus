package web

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"odysseus/internal/i18n"
	"odysseus/internal/schedule"
)

// keyPatterns は、テンプレートと Go のコードからメッセージ ID を拾う形です。
var keyPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\{\{-?\s*(?:t|th)\s+"([a-z0-9_.]+)"`),
	regexp.MustCompile(`\((?:t|th)\s+"([a-z0-9_.]+)"`),
	regexp.MustCompile(`\.(?:T|HTML)\((?:r,\s*)?"([a-z0-9_.]+)"`),
	regexp.MustCompile(`\b(?:page|bare)\((?:w,\s*)?r,\s*"([a-z0-9_.]+)"\)`),
	regexp.MustCompile(`\bTitle:\s+"([a-z0-9_.]+)"`),
	regexp.MustCompile(`\bmsgKey\("([a-z0-9_.]+)"`),
}

// 画面とコードが使うメッセージ ID は、埋め込みの日本語と英語の両方になければならない。
func TestUsedMessageKeysExist(t *testing.T) {
	texts, err := i18n.Load("")
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := texts.Get("ja")
	en, _ := texts.Get("en")
	used := map[string]string{}
	var files []string
	for _, pattern := range []string{"templates/*.html", "*.go", "../export/*.go"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range keyPatterns {
			for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
				if !strings.HasSuffix(m[1], ".") { // "status." + status のような組み立ては下で足す
					used[m[1]] = file
				}
			}
		}
	}
	// 組み立てて引くキー。
	for _, status := range []string{"planning", "active", "closed"} {
		used["status."+status] = "statusLabel"
	}
	for _, color := range schedule.PhaseColors {
		used["color."+color] = "colorLabels"
	}
	for _, day := range []string{"0", "1", "2", "3", "4", "5", "6"} {
		used["weekday."+day] = "timeDay"
	}
	if len(used) < 50 {
		t.Fatalf("too few keys found (%d); patterns may be broken", len(used))
	}
	keys := make([]string, 0, len(used))
	for k := range used {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := ja.Raw(k); !ok {
			t.Errorf("ja.json に %q がありません（%s）", k, used[k])
		}
		if _, ok := en.Raw(k); !ok {
			t.Errorf("en.json に %q がありません（%s）", k, used[k])
		}
	}
}
