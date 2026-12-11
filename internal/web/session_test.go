package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"odysseus/internal/config"
	"odysseus/internal/db"
	"odysseus/internal/store"
)

// newSessionTestServer は初期管理者のパスワードを adminpass1 に変えた状態のサーバを返します。
func newSessionTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	srv, st := newSessionTestApp(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

// newSessionTestApp は newSessionTestServer と同じ状態の画面サーバを、待ち受けを始めずに返します。
func newSessionTestApp(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	database, err := db.Open("sqlite", filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.SQL.Close() })
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	st := store.New(database)
	if _, _, err := st.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	admin, err := st.GetPersonByCode(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdatePassword(ctx, admin.ID, "adminpass1"); err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(st, config.Config{
		DataDir: dir, Driver: "sqlite", StandardMinutes: 480,
		SessionKey: bytes.Repeat([]byte("k"), 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv, st
}

// sessionCookie は c が今持っているログインクッキーの写しです。盗まれたクッキーの再利用を試すのに使います。
func sessionCookie(t *testing.T, c *client) *http.Cookie {
	t.Helper()
	jar := c.http.Jar.(*memJar)
	cookie, ok := jar.cookies["odysseus_session"]
	if !ok {
		t.Fatal("session cookie missing")
	}
	copied := *cookie
	return &copied
}

// homeStatus は cookie だけを付けて / を開き、リダイレクトを追わずに状態を返します。
func homeStatus(t *testing.T, base string, cookie *http.Cookie) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}

func TestLogoutRevokesIssuedCookies(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	admin := newClient(t, ts.URL)
	body := admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	stolen := sessionCookie(t, admin)
	if status, _ := homeStatus(t, ts.URL, stolen); status != http.StatusOK {
		t.Fatalf("before logout: %d", status)
	}
	admin.submit(t, "/logout", url.Values{"csrf": {csrfOf(t, body)}})
	if status, location := homeStatus(t, ts.URL, stolen); status != http.StatusSeeOther || location != "/login" {
		t.Fatalf("after logout: %d %s", status, location)
	}
}

func TestPasswordChangeRevokesOtherCookies(t *testing.T) {
	ts, _ := newSessionTestServer(t)
	first := newClient(t, ts.URL)
	second := newClient(t, ts.URL)
	body := first.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	second.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	other := sessionCookie(t, second)

	first.submit(t, "/password", url.Values{
		"csrf": {csrfOf(t, body)}, "current_password": {"adminpass1"},
		"new_password": {"adminpass2"}, "confirm_password": {"adminpass2"},
	})
	if status, location := homeStatus(t, ts.URL, other); status != http.StatusSeeOther || location != "/login" {
		t.Fatalf("other browser after password change: %d %s", status, location)
	}
	// 変更したブラウザは新しい世代のクッキーで使い続けられる。
	if status, _ := homeStatus(t, ts.URL, sessionCookie(t, first)); status != http.StatusOK {
		t.Fatalf("changing browser after password change: %d", status)
	}
}

// sessionCookieSet は rec の応答がログインクッキーを書いたかを返します。
func sessionCookieSet(rec *httptest.ResponseRecorder) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "odysseus_session" {
			return true
		}
	}
	return false
}

func TestInFlightRequestDoesNotRestoreOldCookie(t *testing.T) {
	srv, st := newSessionTestApp(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	admin := newClient(t, ts.URL)
	admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	old := sessionCookie(t, admin)

	// 古いクッキーで始まったリクエストの途中で、別の画面のログアウトやパスワード変更により世代が上がった状況。
	// この応答が古い世代のクッキーを書くと、あとから届いて新しいクッキーを上書きしてしまう。
	revokeMidway := srv.requireLogin(func(w http.ResponseWriter, r *http.Request) {
		if err := st.RevokeSessions(r.Context(), personFrom(r).ID); err != nil {
			t.Error(err)
		}
		w.Write([]byte("ok"))
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(old)
	rec := httptest.NewRecorder()
	revokeMidway(rec, req)
	if sessionCookieSet(rec) {
		t.Fatal("old-generation cookie was written after the generation changed")
	}

	// 世代が変わらなければ、これまでどおり書き直して有効期限を延ばす。
	admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	plain := srv.requireLogin(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(sessionCookie(t, admin))
	rec = httptest.NewRecorder()
	plain(rec, req)
	if !sessionCookieSet(rec) {
		t.Fatal("cookie was not refreshed")
	}
}
