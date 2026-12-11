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
	flash, warn, errMsg := s.takeNotice(w, r)
	page := loginPage{base: base{Title: "ログイン", Flash: flash, Warn: warn, Error: errMsg, Theme: defaultTheme}, Hint: s.initialHint()}
	s.render(w, http.StatusOK, "login", page)
}

// handleLoginPost は code と password を照合し、成功したらセッションを発行します。
// 同じ接続元からの失敗が続くと、しばらく照合せずに断ります（loginLimiter）。
// ユーザーコードが無いときもダミーのハッシュで照合し、応答時間からコードの有無を推測させません。
func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "入力が不正です。", http.StatusBadRequest)
		return
	}
	code := formText(r, "code")
	password := r.FormValue("password")
	addr := remoteAddr(r)
	page := loginPage{base: base{Title: "ログイン", Theme: defaultTheme}, Code: code, Hint: s.initialHint()}
	if s.logins.blocked(addr, code) {
		page.Warn = "ログインの失敗が続いたため、しばらくログインできません。15 分ほど待ってからやり直してください。"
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
		s.logins.fail(addr, code)
		page.Warn = "ユーザーコードまたはパスワードが違います。"
		s.render(w, http.StatusBadRequest, "login", page)
		return
	}
	s.logins.succeed(addr, code)
	if !auth.Active {
		page.Warn = "このユーザーは無効です。"
		s.render(w, http.StatusBadRequest, "login", page)
		return
	}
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
		s.fail(w, err)
		return
	}
	s.clearSession(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handlePasswordGet は自分のパスワード変更画面を出します。
func (s *Server) handlePasswordGet(w http.ResponseWriter, r *http.Request) {
	page := s.page(w, r, "パスワード変更")
	s.render(w, http.StatusOK, "password", page)
}

// handlePasswordPost は現在のパスワードを確認し、新しいパスワードへ更新します。
func (s *Server) handlePasswordPost(w http.ResponseWriter, r *http.Request) {
	me := personFrom(r)
	page := s.page(w, r, "パスワード変更")
	current := r.FormValue("current_password")
	next := r.FormValue("new_password")
	confirm := r.FormValue("confirm_password")
	auth, err := s.store.GetPersonByCode(r.Context(), me.Code)
	if err != nil {
		s.fail(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(auth.PasswordHash), []byte(current)) != nil {
		page.Warn = "現在のパスワードが違います。"
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if msg := passwordIssue(next, true); msg != "" {
		page.Warn = msg
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if next != confirm {
		page.Warn = "新しいパスワードが一致しません。"
		s.render(w, http.StatusBadRequest, "password", page)
		return
	}
	if err := s.store.UpdatePassword(r.Context(), me.ID, next); err != nil {
		s.fail(w, err)
		return
	}
	if me.MustChangePassword {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "initial-admin.txt"))
	}
	// 変更でログインの世代が進み、他のブラウザのクッキーは使えなくなる。このブラウザには新しい世代で出し直す。
	updated, err := s.store.GetPerson(r.Context(), me.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writeSession(w, updated.ID, updated.SessionVersion, "")
	s.redirect(w, r, "/", "パスワードを変更しました。")
}
