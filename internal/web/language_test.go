package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// ブラウザの言語が英語なら、ログイン画面は英語で出る。選択肢には読み込めた言語がその言語の名前で並ぶ。
func TestLoginPageFollowsAcceptLanguage(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body := readAll(t, res)
	for _, want := range []string{`<html lang="en"`, ">Sign in</button>", `<option value="ja" lang="ja">日本語</option>`, `<option value="en" lang="en" selected>English</option>`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	c := newClient(t, ts.URL)
	if body := c.getBody(t, "/login"); !strings.Contains(body, `<html lang="ja"`) || !strings.Contains(body, ">ログイン</button>") {
		t.Errorf("default should be Japanese:\n%s", body)
	}
}

// ログイン前に選んだ言語はクッキーに残り、ログイン後に選んだ言語は人材に保存される。
func TestLanguageSelection(t *testing.T) {
	ts, st := newSessionTestServer(t)
	c := newClient(t, ts.URL)
	body := c.submit(t, "/language", url.Values{"lang": {"en"}, "next": {"/login"}})
	if !strings.Contains(body, ">Sign in</button>") {
		t.Fatalf("login page should be English:\n%s", body)
	}
	body = c.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	if !strings.Contains(body, "Active projects") {
		t.Fatalf("home should follow the cookie:\n%s", body)
	}
	if _, err := c.http.PostForm(ts.URL+"/language", url.Values{"lang": {"ja"}, "next": {"/"}}); err != nil {
		t.Fatal(err)
	}
	admin, err := st.GetPersonByCode(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if admin.Language != "" {
		t.Fatalf("saved without csrf: %q", admin.Language)
	}
	body = c.submit(t, "/language", url.Values{"lang": {"ja"}, "next": {"/"}, "csrf": {csrfOf(t, body)}})
	if !strings.Contains(body, "進行中のプロジェクト") {
		t.Fatalf("home should be Japanese:\n%s", body)
	}
	admin, err = st.GetPersonByCode(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if admin.Language != "ja" {
		t.Fatalf("language = %q", admin.Language)
	}
	// 人材の設定はクッキーやブラウザの言語より優先する。
	other := newClient(t, ts.URL)
	if _, err := other.http.PostForm(ts.URL+"/language", url.Values{"lang": {"en"}, "next": {"/login"}}); err != nil {
		t.Fatal(err)
	}
	body = other.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	if !strings.Contains(body, "進行中のプロジェクト") {
		t.Fatalf("person setting should win:\n%s", body)
	}
}

// 言語を選んだあとの戻り先は、このサーバの中のパスだけ。外へ向くものは / に戻す。
func TestLanguageRedirectStaysLocal(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cases := map[string]string{
		"/projects?status=active": "/projects?status=active",
		"/%2F/evil.example":       "/%2F/evil.example",
		"//evil.example/":         "/",
		"/\\evil.example":         "/",
		"/\t/evil.example":        "/",
		"https://evil.example/":   "/",
		"":                        "/",
	}
	for next, want := range cases {
		res, err := noFollow.PostForm(ts.URL+"/language", url.Values{"lang": {"en"}, "next": {next}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || got != want {
			t.Errorf("%q: status %d, Location %q, want %q", next, res.StatusCode, got, want)
		}
	}
}

func TestLanguageRejectsUnknownTag(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	res, err := http.PostForm(ts.URL+"/language", url.Values{"lang": {"xx"}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", res.StatusCode)
	}
}

func TestIsLocalURL(t *testing.T) {
	cases := map[string]bool{
		"/projects?status=active": true,
		"/login":                  true,
		"/time?date=2026-04-01":   true,
		"/%2F/evil.example":       true, // パスの中の %2F はブラウザでもパスのまま
		"//evil.example/":         false,
		"/\\evil.example":         false,
		"/\t/evil.example":        false,
		"/\n/evil.example":        false,
		"https://evil.example/":   false,
		"javascript:alert(1)":     false,
		"evil.example":            false,
		"":                        false,
	}
	for in, want := range cases {
		if got := isLocalURL(in); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func readAll(t *testing.T, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
