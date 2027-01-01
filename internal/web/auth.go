package web

import (
	"net/http"
	"os"
	"path/filepath"

	"golang.org/x/crypto/bcrypt"
)

// loginPage はログイン画面です。Code は入力し直すユーザーコード、Hint は初期パスワードの案内です。
type loginPage struct {
	base
	Code string
	Hint string
}

// handleLoginGet はログイン画面を出します。ログイン済みならホームかパスワード変更へ進みます。
func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	if me, _, ok := s.current(r); ok {
		if me.MustChangePassword {
			http.Redirect(w, r, "/password", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	b := s.page(w, r, "login.title")
	b.Theme = defaultTheme
	page := loginPage{base: b, Hint: s.initialHint(s.locale(r))}
	s.render(w, http.StatusOK, "login", page)
}

// handleLoginPost は code と password を照合し、成功したらセッションを発行します。
// 同じ接続元からの失敗が続くと、しばらく照合せずに断ります（loginLimiter）。
// ユーザーコードが無いときもダミーのハッシュで照合し、応答時間からコードの有無を推測させません。
func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		http.Error(w, s.T(r, "error.bad_input"), http.StatusBadRequest)
		return
	}
	code := formText(r, "code")
	password := r.FormValue("password")
	addr := remoteAddr(r)
	b := s.bare(r, "login.title")
	b.Theme, b.Path = defaultTheme, "/login"
	page := loginPage{base: b, Code: code, Hint: s.initialHint(s.locale(r))}
	if !s.logins.begin(addr, code) {
		actor, actorID := s.loginAuditActor(r, code)
		s.auditLogin(r, "deny", actor, actorID, "blocked")
		page.Warn = s.T(r, "login.blocked")
		s.render(w, http.StatusTooManyRequests, "login", page)
		return
	}
	auth, err := s.store.GetPersonByCode(r.Context(), code)
	hash := []byte(auth.PasswordHash)
	if err != nil {
		hash = s.dummyHash
	}
	matched := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	if err != nil || !matched || len(password) > 72 {
		actor, actorID := unknownLoginActor, ""
		if err == nil {
			actor, actorID = auth.Code, auth.ID
		}
		s.auditLogin(r, "fail", actor, actorID, "mismatch")
		page.Warn = s.T(r, "login.failed")
		s.render(w, http.StatusBadRequest, "login", page)
		return
	}
	s.logins.succeed(addr, code)
	if !auth.Active {
		s.auditLogin(r, "fail", auth.Code, auth.ID, "inactive")
		page.Warn = s.T(r, "login.inactive")
		s.render(w, http.StatusBadRequest, "login", page)
		return
	}
	s.auditLogin(r, "ok", auth.Code, auth.ID, "")
	s.writeSession(w, auth.ID, auth.SessionVersion, "")
	if auth.MustChangePassword {
		http.Redirect(w, r, "/password", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// handleLogout はセッションを消してログイン画面へ戻します。
// ログインの世代を進めるので、同じ人の発行済みクッキーは（他のブラウザの分も）すべて使えなくなります。
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RevokeSessions(r.Context(), personFrom(r).ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "logout", personFrom(r).ID, personFrom(r).Code, "")
	s.clearSession(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handlePasswordGet は自分のパスワード変更画面を出します。
func (s *Server) handlePasswordGet(w http.ResponseWriter, r *http.Request) {
	page := s.page(w, r, "password.title")
	s.render(w, http.StatusOK, "password", page)
}

// handlePasswordPost は現在のパスワードを確認し、新しいパスワードへ更新します。
func (s *Server) handlePasswordPost(w http.ResponseWriter, r *http.Request) {
	me := personFrom(r)
	page := s.page(w, r, "password.title")
	current := r.FormValue("current_password")
	next := r.FormValue("new_password")
	confirm := r.FormValue("confirm_password")
	auth, err := s.store.GetPersonByCode(r.Context(), me.Code)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(auth.PasswordHash), []byte(current)) != nil {
		s.auditEvent(r, "fail", "password_change", me.ID, me.Code, "wrong_current")
		page.Warn = s.T(r, "password.wrong_current")
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if msg := passwordIssue(s.locale(r), next, true); msg != "" {
		page.Warn = msg
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if next != confirm {
		page.Warn = s.T(r, "password.mismatch")
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if err := s.store.UpdatePassword(r.Context(), me.ID, next); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "password_change", me.ID, me.Code, "")
	if me.MustChangePassword {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "initial-admin.txt"))
	}
	// 変更でログインの世代が進み、他のブラウザのクッキーは使えなくなる。このブラウザには新しい世代で出し直す。
	updated, err := s.store.GetPerson(r.Context(), me.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.writeSession(w, updated.ID, updated.SessionVersion, "")
	s.redirect(w, r, "/", s.T(r, "password.changed"))
}
