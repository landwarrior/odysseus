package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func mustLoad(t *testing.T, dir string) *Catalog {
	t.Helper()
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// 埋め込みの日本語と英語は、キーと差し込み名が揃っていなければならない。
func TestEmbeddedLocalesMatch(t *testing.T) {
	c := mustLoad(t, "")
	ja, _ := c.Get("ja")
	en, _ := c.Get("en")
	if ja.Name != "日本語" || en.Name != "English" {
		t.Fatalf("names: %q %q", ja.Name, en.Name)
	}
	jaKeys := ja.Keys()
	enKeys := en.Keys()
	inEn := map[string]bool{}
	for _, k := range enKeys {
		inEn[k] = true
	}
	inJa := map[string]bool{}
	for _, k := range jaKeys {
		inJa[k] = true
		if !inEn[k] {
			t.Errorf("en.json に %q がありません", k)
		}
	}
	for _, k := range enKeys {
		if !inJa[k] {
			t.Errorf("ja.json に %q がありません", k)
		}
	}
	placeholder := regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)
	for _, k := range jaKeys {
		jv, _ := ja.Raw(k)
		ev, ok := en.Raw(k)
		if !ok {
			continue
		}
		if a, b := sortedMatches(placeholder, jv), sortedMatches(placeholder, ev); a != b {
			t.Errorf("%q の差し込みが違います: ja=%s en=%s", k, a, b)
		}
		if strings.TrimSpace(ev) == "" || strings.TrimSpace(jv) == "" {
			t.Errorf("%q が空です", k)
		}
	}
}

func sortedMatches(re *regexp.Regexp, s string) string {
	seen := map[string]bool{}
	for _, m := range re.FindAllString(s, -1) {
		seen[m] = true
	}
	var out []string
	for m := range seen {
		out = append(out, m)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// 外部フォルダの言語は追加でき、同じタグは上書きになり、訳していないキーは英語で出る。
func TestLoadExtraDir(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("de.json", `{"_name":"Deutsch","test.only_de":"Hallo {name}"}`)
	write("EN.json", `{"test.override":"Overridden"}`)
	write("readme.txt", `ignored`)
	c := mustLoad(t, dir)
	de, ok := c.Get("DE")
	if !ok || de.Name != "Deutsch" {
		t.Fatalf("de: %v %+v", ok, de)
	}
	if got := de.T("test.only_de", "name", "Welt"); got != "Hallo Welt" {
		t.Errorf("de: %q", got)
	}
	if got := de.T("test.override"); got != "Overridden" {
		t.Errorf("fallback to en: %q", got)
	}
	en, _ := c.Get("en")
	if en.Name != "English" {
		t.Errorf("en name kept: %q", en.Name)
	}
	if got := de.T("no.such.key"); got != "no.such.key" {
		t.Errorf("missing: %q", got)
	}
	var tags []string
	for _, loc := range c.Locales() {
		tags = append(tags, loc.Tag)
	}
	if strings.Join(tags, ",") != "de,en,ja" {
		t.Errorf("tags: %v", tags)
	}
}

func TestLoadMissingDirIsFine(t *testing.T) {
	mustLoad(t, filepath.Join(t.TempDir(), "nope"))
}

func TestLoadRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x y.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("bad tag accepted")
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fr.json"), []byte(`{"a":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("bad json accepted")
	}
}

func TestMatch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pt-br.json"), []byte(`{"_name":"Português"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := mustLoad(t, dir)
	cases := map[string]string{
		"en-US,en;q=0.9":       "en",
		"fr-FR, ja;q=0.5":      "ja",
		"pt":                   "pt-BR",
		"PT-br":                "pt-BR",
		"de, en;q=0, ja;q=0.1": "ja",
		"en;q=0.2, ja;q=0.8":   "ja",
	}
	for header, want := range cases {
		loc, ok := c.Match(header)
		if !ok || loc.Tag != want {
			t.Errorf("%q: got %v %v, want %s", header, loc, ok, want)
		}
	}
	if _, ok := c.Match("fr, *"); ok {
		t.Error("fr matched")
	}
}

func TestCanonicalTag(t *testing.T) {
	cases := map[string]string{"EN": "en", "pt_br": "pt-BR", "zh-hant-tw": "zh-Hant-TW", "es-419": "es-419"}
	for in, want := range cases {
		if got, ok := CanonicalTag(in); !ok || got != want {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "e", "../ja", "ja.json"} {
		if _, ok := CanonicalTag(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestHTMLEscapesArgsOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ja.json"), []byte(`{"test.html":"<a href=\"/x\">{name}</a>"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := mustLoad(t, dir)
	loc, _ := c.Get("ja")
	if got := string(loc.HTML("test.html", "name", "<b>")); got != `<a href="/x">&lt;b&gt;</a>` {
		t.Errorf("%s", got)
	}
}
