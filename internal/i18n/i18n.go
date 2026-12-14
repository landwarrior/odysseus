// Package i18n は画面の文言を、言語ごとのファイルから引きます。
//
// 言語ファイルは 1 言語 1 つの平らな JSON で、名前は BCP 47 の言語タグ（ja.json、en.json、pt-BR.json）です。
// キーがメッセージ ID、値が文です。_name はその言語で書いた言語名で、選択肢に出します。
// 文の中の {name} は、T に渡した同じ名前の値に置き換えます。
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

//go:embed locales/*.json
var embedded embed.FS

const (
	// Default はどの言語にも合わないときに使う言語です。
	Default = "ja"
	// Fallback は、ある言語にキーが無いときに次に探す言語です。
	Fallback = "en"
	// nameKey は言語ファイルの中の、自分の言語名のキーです。
	nameKey = "_name"
)

// Locale は 1 言語の文の集まりです。Tag は正規化した言語タグ、Name はその言語で書いた言語名です。
type Locale struct {
	Tag      string
	Name     string
	msgs     map[string]string
	fallback []*Locale
}

// Catalog は読み込めたすべての言語です。
type Catalog struct {
	byTag map[string]*Locale
	list  []*Locale
}

// tagPattern は受け付ける言語タグの形です。言語 2〜3 文字と、ハイフン区切りの続き（文字種や地域）です。
var tagPattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Load は埋め込みの言語ファイルを読み、extraDir があればその *.json も重ねて読みます。
// extraDir のファイルが新しいタグなら言語が増え、既にあるタグならその言語のキーを上書きします。
// extraDir が空か存在しないときは埋め込みだけです。ファイル名や JSON が不正なら error です。
func Load(extraDir string) (*Catalog, error) {
	c := &Catalog{byTag: map[string]*Locale{}}
	if err := c.readFS(embedded, "locales"); err != nil {
		return nil, err
	}
	if extraDir != "" {
		info, err := os.Stat(extraDir)
		switch {
		case err == nil && info.IsDir():
			if err := c.readFS(os.DirFS(extraDir), "."); err != nil {
				return nil, fmt.Errorf("%s: %w", extraDir, err)
			}
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	if c.byTag[strings.ToLower(Default)] == nil || c.byTag[strings.ToLower(Fallback)] == nil {
		return nil, errors.New("i18n: ja と en の言語ファイルが必要です")
	}
	c.link()
	return c, nil
}

// readFS は fsys の dir にある *.json を読み、言語として足します。
func (c *Catalog) readFS(fsys fs.FS, dir string) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(name), ".json") {
			continue
		}
		tag, ok := CanonicalTag(strings.TrimSuffix(name, filepath.Ext(name)))
		if !ok {
			return fmt.Errorf("言語タグとして読めないファイル名です: %s", name)
		}
		raw, err := fs.ReadFile(fsys, pathJoin(dir, name))
		if err != nil {
			return err
		}
		var msgs map[string]string
		if err := json.Unmarshal(raw, &msgs); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		c.merge(tag, msgs)
	}
	return nil
}

// pathJoin は fs.FS 用に、dir と name をスラッシュでつなぎます。
func pathJoin(dir, name string) string {
	if dir == "." || dir == "" {
		return name
	}
	return dir + "/" + name
}

// merge は tag の言語に msgs を足します。同じキーは msgs の値で上書きします。
func (c *Catalog) merge(tag string, msgs map[string]string) {
	key := strings.ToLower(tag)
	loc := c.byTag[key]
	if loc == nil {
		loc = &Locale{Tag: tag, msgs: map[string]string{}}
		c.byTag[key] = loc
	}
	for k, v := range msgs {
		loc.msgs[k] = v
	}
	if name := loc.msgs[nameKey]; name != "" {
		loc.Name = name
	} else {
		loc.Name = tag
	}
}

// link は一覧を作り、各言語の探し先（英語、次に日本語）を決めます。
func (c *Catalog) link() {
	c.list = c.list[:0]
	for _, loc := range c.byTag {
		c.list = append(c.list, loc)
	}
	sort.Slice(c.list, func(i, j int) bool { return c.list[i].Tag < c.list[j].Tag })
	en := c.byTag[strings.ToLower(Fallback)]
	ja := c.byTag[strings.ToLower(Default)]
	for _, loc := range c.list {
		loc.fallback = nil
		for _, next := range []*Locale{en, ja} {
			if next != loc {
				loc.fallback = append(loc.fallback, next)
			}
		}
	}
}

// Locales は選べる言語を、タグの順で返します。
func (c *Catalog) Locales() []*Locale { return c.list }

// Default は既定の言語（日本語）です。
func (c *Catalog) Default() *Locale { return c.byTag[strings.ToLower(Default)] }

// Get は tag の言語を返します。大文字小文字は問いません。無ければ false です。
func (c *Catalog) Get(tag string) (*Locale, bool) {
	loc, ok := c.byTag[strings.ToLower(strings.TrimSpace(tag))]
	return loc, ok
}

// Match は header（Accept-Language）から、読み込めた言語のうち最も合うものを返します。
// まずタグが同じもの、無ければ言語部分が同じもの（en-US に対する en、pt に対する pt-BR）を探します。
// 1 つも合わなければ false です。
func (c *Catalog) Match(header string) (*Locale, bool) {
	for _, want := range parseAcceptLanguage(header) {
		if loc, ok := c.Get(want); ok {
			return loc, true
		}
		base := strings.ToLower(primary(want))
		for _, loc := range c.list {
			if strings.ToLower(primary(loc.Tag)) == base {
				return loc, true
			}
		}
	}
	return nil, false
}

// primary は tag の言語部分（最初のハイフンの前）です。
func primary(tag string) string {
	p, _, _ := strings.Cut(tag, "-")
	return p
}

// parseAcceptLanguage は header を、品質値の高い順の言語タグにします。q=0 と * は除きます。
func parseAcceptLanguage(header string) []string {
	type item struct {
		tag string
		q   float64
	}
	var items []item
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		tag := strings.TrimSpace(fields[0])
		if tag == "" || tag == "*" {
			continue
		}
		q := 1.0
		for _, f := range fields[1:] {
			f = strings.TrimSpace(f)
			if v, ok := strings.CutPrefix(f, "q="); ok {
				if n, err := strconv.ParseFloat(v, 64); err == nil {
					q = n
				}
			}
		}
		if q <= 0 {
			continue
		}
		items = append(items, item{tag, q})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].q > items[j].q })
	tags := make([]string, 0, len(items))
	for _, it := range items {
		tags = append(tags, it.tag)
	}
	return tags
}

// CanonicalTag は raw を言語タグの書き方に揃えます（言語は小文字、4 文字の文字種は先頭大文字、2 文字の地域は大文字）。
// タグとして読めなければ false です。
func CanonicalTag(raw string) (string, bool) {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "_", "-")
	if !tagPattern.MatchString(raw) {
		return "", false
	}
	parts := strings.Split(raw, "-")
	parts[0] = strings.ToLower(parts[0])
	for i := 1; i < len(parts); i++ {
		switch len(parts[i]) {
		case 2:
			parts[i] = strings.ToUpper(parts[i])
		case 4:
			parts[i] = strings.ToUpper(parts[i][:1]) + strings.ToLower(parts[i][1:])
		default:
			parts[i] = strings.ToLower(parts[i])
		}
	}
	return strings.Join(parts, "-"), true
}

// Has は l か探し先のどれかに key があれば真です。
func (l *Locale) Has(key string) bool {
	_, ok := l.lookup(key)
	return ok
}

// lookup は key を l、英語、日本語の順に探します。
func (l *Locale) lookup(key string) (string, bool) {
	if v, ok := l.msgs[key]; ok {
		return v, true
	}
	for _, next := range l.fallback {
		if v, ok := next.msgs[key]; ok {
			return v, true
		}
	}
	return "", false
}

// T は key の文を返します。args は名前と値の組の並びで、文の {名前} を値に置き換えます。
// どの言語にも key が無いときは key をそのまま返します。
func (l *Locale) T(key string, args ...any) string {
	msg, ok := l.lookup(key)
	if !ok {
		return key
	}
	return fill(msg, args, func(v any) string { return fmt.Sprint(v) })
}

// HTML は T と同じですが、文そのものは HTML として信頼し、差し込む値だけをエスケープします。
// リンクを含む説明文に使います。
func (l *Locale) HTML(key string, args ...any) template.HTML {
	msg, ok := l.lookup(key)
	if !ok {
		return template.HTML(template.HTMLEscapeString(key))
	}
	return template.HTML(fill(msg, args, func(v any) string { return template.HTMLEscapeString(fmt.Sprint(v)) }))
}

// fill は msg の {名前} を、args（名前と値の組）の値を format したものに置き換えます。
func fill(msg string, args []any, format func(any) string) string {
	if len(args) == 0 || !strings.Contains(msg, "{") {
		return msg
	}
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, "{"+fmt.Sprint(args[i])+"}", format(args[i+1]))
	}
	return strings.NewReplacer(pairs...).Replace(msg)
}

// Keys は l 自身が持つキーを並べて返します。_name は除きます。テストで言語ファイルを比べるために使います。
func (l *Locale) Keys() []string {
	keys := make([]string, 0, len(l.msgs))
	for k := range l.msgs {
		if k != nameKey {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// Raw は l 自身が持つ key の文を、置き換えなしで返します。探し先は見ません。
func (l *Locale) Raw(key string) (string, bool) {
	v, ok := l.msgs[key]
	return v, ok
}
