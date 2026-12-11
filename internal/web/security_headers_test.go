package web

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestSecurityHeaders(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	for _, path := range []string{"/login", "/static/app.css"} {
		res, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s X-Frame-Options = %q", path, got)
		}
		csp := res.Header.Get("Content-Security-Policy")
		for _, want := range []string{"script-src 'self'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s CSP %q lacks %q", path, csp, want)
			}
		}
	}
}

// TestTemplatesHaveNoInlineScript は、CSP で止まるインラインのスクリプト・イベント属性・style 属性が
// テンプレートに戻ってきていないことを確かめます。
func TestTemplatesHaveNoInlineScript(t *testing.T) {
	inlineScript := regexp.MustCompile(`<script(\s[^>]*)?>\s*[^<\s]`)
	scriptTag := regexp.MustCompile(`<script[^>]*>`)
	handler := regexp.MustCompile(`\son[a-z]+\s*=`)
	styleAttr := regexp.MustCompile(`\sstyle\s*=`)
	err := fs.WalkDir(assets, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(assets, path)
		if err != nil {
			return err
		}
		body := string(b)
		for _, tag := range scriptTag.FindAllString(body, -1) {
			if !strings.Contains(tag, "src=") {
				t.Errorf("%s: inline <script> without src: %s", path, tag)
			}
		}
		if loc := inlineScript.FindStringIndex(body); loc != nil {
			t.Errorf("%s: inline script body near %q", path, body[loc[0]:min(loc[1]+40, len(body))])
		}
		if m := handler.FindString(body); m != "" {
			t.Errorf("%s: inline event handler %q", path, m)
		}
		if m := styleAttr.FindString(body); m != "" {
			t.Errorf("%s: inline style attribute %q", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
