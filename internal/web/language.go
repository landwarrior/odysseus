package web

import (
	"net/http"
	"net/url"
	"strings"

	"odysseus/internal/audit"
	"odysseus/internal/i18n"
	"odysseus/internal/store"
)

// langCookie は、ログイン前の画面にも使う表示言語のクッキーです。
const langCookie = "odysseus_lang"

// langCookieAge はそのクッキーの有効期間（秒）です。1 年です。
const langCookieAge = 365 * 24 * 60 * 60

// locale は r の表示言語です。ログインを確かめた画面では、そのとき決めた言語をそのまま使います。
func (s *Server) locale(r *http.Request) *i18n.Locale {
	if loc, ok := r.Context().Value(ctxLocale).(*i18n.Locale); ok {
		return loc
	}
	return s.resolveLocale(r, personFrom(r))
}

// resolveLocale は me（ログイン中の利用者。未ログインなら nil）と r から表示言語を決めます。
// 人材に保存した言語、クッキー、Accept-Language の順に見て、どれも合わなければ日本語です。
func (s *Server) resolveLocale(r *http.Request, me *store.Person) *i18n.Locale {
	if me != nil && me.Language != "" {
		if loc, ok := s.texts.Get(me.Language); ok {
			return loc
		}
	}
	if c, err := r.Cookie(langCookie); err == nil {
		if loc, ok := s.texts.Get(c.Value); ok {
			return loc
		}
	}
	if loc, ok := s.texts.Match(r.Header.Get("Accept-Language")); ok {
		return loc
	}
	return s.texts.Default()
}

// T は r の表示言語で key の文を返します。args は名前と値の組です。
func (s *Server) T(r *http.Request, key string, args ...any) string {
	return s.locale(r).T(key, args...)
}

// handleLanguage は lang の言語を選び、next の画面へ戻します。
// ログイン中なら CSRF を確かめて人材にも保存します。ログイン前はクッキーだけです。
func (s *Server) handleLanguage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.resolveLocale(r, nil).T("error.bad_form"), http.StatusBadRequest)
		return
	}
	loc, ok := s.texts.Get(formText(r, "lang"))
	if !ok {
		http.Error(w, s.resolveLocale(r, nil).T("error.bad_language"), http.StatusBadRequest)
		return
	}
	if me, sess, ok := s.current(r); ok {
		if !csrfOK(r.FormValue("csrf"), sess.CSRF) {
			s.audit.Write(audit.Event{
				Result: "deny", Action: "csrf", ActorID: me.ID, Actor: me.Code, Target: r.URL.Path, Addr: remoteAddr(r),
			})
			http.Error(w, loc.T("error.csrf"), http.StatusBadRequest)
			return
		}
		if err := s.store.UpdateLanguage(r.Context(), me.ID, loc.Tag); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: langCookie, Value: loc.Tag, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: langCookieAge,
	})
	// 戻り先は、読み直した URL にホストがなく、このサーバの中のパスのときだけ使う。
	// url.Parse の結果のホスト名を確かめる形は、CodeQL がオープンリダイレクトの対策として認める書き方。
	next := r.FormValue("next")
	target := "/"
	if u, err := url.Parse(next); err == nil && u.Hostname() == "" && isLocalURL(next) {
		target = u.String()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// isLocalURL は next が、このサーバの中のパス（/ で始まる）なら true を返します。
// 他のサイトへ飛ばされないよう、// や /\ で始まるもの、スキームやホストを持つもの、制御文字を含むものは受けません。
// ブラウザはタブや改行を捨てて読むため、"/\t/evil" が "//evil" にならないよう、制御文字は url.Parse で弾きます。
func isLocalURL(next string) bool {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return false
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == ""
}
