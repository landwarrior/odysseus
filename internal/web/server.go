// Package web はブラウザへ返す画面と、入力の受け取りです。
//
// ハンドラの w はブラウザへの応答、r は届いたリクエストです。
// ログイン中の利用者は r から取ります。パスの {id} は r.PathValue("id") です。
// 各ハンドラの説明では、w と r を繰り返しません。
package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"odysseus/internal/audit"
	"odysseus/internal/calc"
	"odysseus/internal/config"
	"odysseus/internal/i18n"
	"odysseus/internal/store"

	"golang.org/x/crypto/bcrypt"
)

//go:embed templates static
var assets embed.FS

// Server は画面の描画と、ログイン状態の確認を持っています。
// tmpls は言語タグごとのテンプレート集合で、t などの関数がその言語に結び付いています。
// Dev のときは webDir から、リクエストごとにテンプレートを読み直します。
// logins はログイン失敗の回数、dummyHash は存在しないユーザーコードでも照合の時間を揃えるためのハッシュです。
type Server struct {
	store     *store.Store
	cfg       config.Config
	texts     *i18n.Catalog
	tmpls     map[string]*template.Template
	webDir    string
	logins    *loginLimiter
	dummyHash []byte
	audit     *audit.Logger
}

// SetAudit は s の監査ログを logger にします。logger が nil なら書きません。
func (s *Server) SetAudit(logger *audit.Logger) {
	s.audit = logger
}

// auditEvent はログイン中の操作を監査ログへ書きます。logger が無ければ何もしません。
// targetID は対象の ID、target はコードや名前です。
func (s *Server) auditEvent(r *http.Request, result, action, targetID, target, detail string) {
	e := audit.Event{Result: result, Action: action, TargetID: targetID, Target: target, Detail: detail, Addr: remoteAddr(r)}
	if me := personFrom(r); me != nil {
		e.ActorID = me.ID
		e.Actor = me.Code
	}
	s.audit.Write(e)
}

// auditLogin はログインの試行を監査ログへ書きます。code は記録用で、存在しない値は呼び出し側で伏せます。
func (s *Server) auditLogin(r *http.Request, result, code, actorID, detail string) {
	s.audit.Write(audit.Event{
		Result: result, Action: "login", ActorID: actorID, Actor: code, Detail: detail, Addr: remoteAddr(r),
	})
}

const (
	auditLoginCodeMax = 64
	unknownLoginActor = "-"
)

// loginAuditActor はログイン試行の記録用に、存在するユーザーコードだけを返します。
// 無いコードや長すぎる入力は伏せ、パスワードの打ち間違いが残らないようにします。
func (s *Server) loginAuditActor(r *http.Request, code string) (actor, actorID string) {
	code = clipRunes(code, auditLoginCodeMax)
	auth, err := s.store.GetPersonByCode(r.Context(), code)
	if err != nil {
		return unknownLoginActor, ""
	}
	return auth.Code, auth.ID
}

// clipRunes は s を n 文字までに切ります。
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// base はどの画面にも共通の見出し、CSRF トークン、通知、ログイン利用者です。
// Flash は成功、Warn は入力や業務ルールの誤り、Error は想定外の失敗です。
// Theme は light または dark で、人材テーブルへ保存します。
// Lang は表示言語のタグ、Locales は選べる言語、Path は言語を切り替えたあとに戻る先です。
type base struct {
	Title   string
	CSRF    string
	Flash   string
	Warn    string
	Error   string
	Theme   string
	Me      *store.Person
	Lang    string
	Locales []*i18n.Locale
	Path    string
}

// langTag は描画に使う言語のタグです。render がテンプレート集合を選ぶときに使います。
func (b base) langTag() string { return b.Lang }

// session はログインクッキーの中身です。CSRF はフォーム改ざんの照合に使います。
// Ver は発行時の人材のログイン世代です。人材側の世代が進んでいたら、このクッキーは使えません。
type session struct {
	PersonID string `json:"pid"`
	Ver      int64  `json:"ver"`
	CSRF     string `json:"csrf"`
	Exp      int64  `json:"exp"`
}

// ctxKey は、リクエストの中に利用者とセッションを入れるときのキーの型です。
type ctxKey int

const (
	ctxPerson ctxKey = iota
	ctxSession
	ctxLocale
)

// NewServer は st（保存処理）と cfg（設定）から画面サーバを作ります。
// cfg.SessionKey が 32 バイト未満のときは error です。
func NewServer(st *store.Store, cfg config.Config) (*Server, error) {
	if len(cfg.SessionKey) < 32 {
		return nil, errors.New("session key is missing")
	}
	if cfg.StandardMinutes <= 0 {
		cfg.StandardMinutes = 480
	}
	texts, err := i18n.Load(filepath.Join(cfg.DataDir, "locales"))
	if err != nil {
		return nil, fmt.Errorf("言語ファイル: %w", err)
	}
	dummyHash, err := bcrypt.GenerateFromPassword([]byte(newToken()), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	s := &Server{store: st, cfg: cfg, texts: texts, logins: newLoginLimiter(), dummyHash: dummyHash}
	if cfg.Dev {
		s.webDir = cfg.WebDir
		if _, err := s.loadTemplates(texts.Default()); err != nil {
			return nil, fmt.Errorf("開発モードのテンプレート (%s): %w", filepath.Join(cfg.WebDir, "templates"), err)
		}
		return s, nil
	}
	s.tmpls = map[string]*template.Template{}
	for _, loc := range texts.Locales() {
		tmpl, err := template.New("").Funcs(s.funcs(loc)).ParseFS(assets, "templates/*.html")
		if err != nil {
			return nil, err
		}
		s.tmpls[loc.Tag] = tmpl
	}
	return s, nil
}

// funcs はテンプレートから呼ぶ関数です。文言を返すものは loc の言語で返します。
func (s *Server) funcs(loc *i18n.Locale) template.FuncMap {
	return template.FuncMap{
		"t":      loc.T,
		"th":     loc.HTML,
		"yen":    calc.FormatYen,
		"yenp":   func(n *int64) string { return formatYenPtr(loc, n) },
		"nump":   formatNumberPtr,
		"hours":  calc.FormatHours,
		"pdays":  func(n int64) string { return calc.FormatPersonDays(n, s.cfg.StandardMinutes) },
		"status": func(status string) string { return statusLabel(loc, status) },
		"sub":    func(a, b int64) int64 { return a - b },
		"pct":    func(f float64) string { return num(f) + "%" },
		"num":    num,
		"join":   func(items []string) string { return strings.Join(items, loc.T("common.list_sep")) },
		"day": func(s string) string {
			if s == "" {
				return "—"
			}
			return s
		},
	}
}

// Handler は URL と処理の対応表を返します。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", s.handleLoginGet)
	mux.HandleFunc("POST /login", s.handleLoginPost)
	mux.HandleFunc("POST /logout", s.requireLogin(s.handleLogout))
	mux.HandleFunc("GET /password", s.requireLogin(s.handlePasswordGet))
	mux.HandleFunc("POST /password", s.requireLogin(s.handlePasswordPost))
	mux.HandleFunc("POST /theme", s.requireLogin(s.handleThemeSave))
	mux.HandleFunc("POST /language", s.handleLanguage)
	mux.HandleFunc("GET /", s.requireLogin(s.handleHome))

	mux.HandleFunc("GET /projects", s.requireLogin(s.handleProjects))
	mux.HandleFunc("POST /projects/allocations", s.requireLogin(s.handleAllocationSave))
	mux.HandleFunc("GET /projects/new", s.requireProjectCreator(s.handleProjectNew))
	mux.HandleFunc("POST /projects", s.requireProjectCreator(s.handleProjectCreate))
	mux.HandleFunc("GET /projects/{id}", s.requireProjectEditor(s.handleProjectEdit))
	mux.HandleFunc("POST /projects/{id}", s.requireProjectEditor(s.handleProjectUpdate))
	mux.HandleFunc("POST /projects/{id}/delete", s.requireProjectEditor(s.handleProjectDelete))
	mux.HandleFunc("GET /projects/{id}/schedule", s.requireLogin(s.handleProjectSchedule))
	mux.HandleFunc("GET /projects/{id}/assign", s.requireProjectEditor(s.handleAssign))
	mux.HandleFunc("POST /projects/{id}/assignments", s.requireProjectEditor(s.handleAssignCreate))
	mux.HandleFunc("POST /projects/{id}/assignments/{aid}", s.requireProjectEditor(s.handleAssignUpdate))
	mux.HandleFunc("POST /projects/{id}/assignments/{aid}/delete", s.requireProjectEditor(s.handleAssignDelete))
	mux.HandleFunc("GET /projects/{id}/forecast", s.requireProjectEditor(s.handleForecast))

	mux.HandleFunc("GET /people", s.requireAdmin(s.handlePeople))
	mux.HandleFunc("GET /people/new", s.requireAdmin(s.handlePersonNew))
	mux.HandleFunc("POST /people", s.requireAdmin(s.handlePersonCreate))
	mux.HandleFunc("GET /people/{id}", s.requireAdmin(s.handlePersonEdit))
	mux.HandleFunc("POST /people/{id}", s.requireAdmin(s.handlePersonUpdate))
	mux.HandleFunc("POST /people/{id}/delete", s.requireAdmin(s.handlePersonDelete))
	mux.HandleFunc("POST /people/{id}/rates", s.requireAdmin(s.handleRateCreate))
	mux.HandleFunc("POST /people/{id}/rates/{rateID}/delete", s.requireAdmin(s.handleRateDelete))

	mux.HandleFunc("GET /roles", s.requireAdmin(s.handleRoles))
	mux.HandleFunc("POST /roles", s.requireAdmin(s.handleRoleCreate))
	mux.HandleFunc("POST /roles/{id}/move", s.requireAdmin(s.handleRoleMove))
	mux.HandleFunc("POST /roles/{id}", s.requireAdmin(s.handleRoleUpdate))
	mux.HandleFunc("POST /roles/{id}/delete", s.requireAdmin(s.handleRoleDelete))
	mux.HandleFunc("GET /processes", s.requireAdmin(s.handleProcesses))
	mux.HandleFunc("POST /processes", s.requireAdmin(s.handleProcessCreate))
	mux.HandleFunc("POST /processes/{id}/move", s.requireAdmin(s.handleProcessMove))
	mux.HandleFunc("POST /processes/{id}", s.requireAdmin(s.handleProcessUpdate))
	mux.HandleFunc("POST /processes/{id}/delete", s.requireAdmin(s.handleProcessDelete))

	mux.HandleFunc("GET /holidays", s.requireAdmin(s.handleHolidays))
	mux.HandleFunc("GET /holidays.json", s.requireLogin(s.handleHolidaysJSON))
	mux.HandleFunc("POST /holidays", s.requireAdmin(s.handleHolidayCreate))
	mux.HandleFunc("POST /holidays/{date}", s.requireAdmin(s.handleHolidayUpdate))
	mux.HandleFunc("POST /holidays/{date}/delete", s.requireAdmin(s.handleHolidayDelete))

	mux.HandleFunc("GET /time", s.requireLogin(s.handleTime))
	mux.HandleFunc("POST /time", s.requireLogin(s.handleTimeSave))
	mux.HandleFunc("GET /time/export", s.requireLogin(s.handleTimeExport))
	mux.HandleFunc("GET /time/{projectID}", s.requireLogin(s.handleTimeProjectRedirect))

	if s.cfg.Dev {
		staticDir := filepath.Join(s.webDir, "static")
		mux.Handle("GET /static/", http.StripPrefix("/static/", noCacheFileServer(http.Dir(staticDir))))
	} else {
		sub, err := fs.Sub(assets, "static")
		if err != nil {
			panic(err)
		}
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	}
	return secure(mux)
}

// noCacheFileServer は root 配下のファイルを返し、ブラウザにキャッシュさせません。
// 開発モードで CSS/JS を書き換えたあと、再読み込みだけで反映するためのものです。
func noCacheFileServer(root http.FileSystem) http.Handler {
	files := http.FileServer(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
}

// contentSecurityPolicy は画面に許す読み込み先です。
// スクリプトとスタイルは /static のファイルだけで、HTML 内の <script> や onclick 属性、style 属性は動きません。
// CSS の data: の SVG アイコンのため、画像だけ data: を許します。frame-ancestors で他サイトへの埋め込みを禁じます。
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// secure は next の前に、内容の種類の誤認、他サイトへの埋め込み、想定外のスクリプトを防ぐヘッダを付けます。
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

// requireLogin は next の前に、ログイン済みかを確認します。未ログインはログイン画面へ戻します。
// パスワード変更が済んでいなければ、変更画面以外へは進ませません。
func (s *Server) requireLogin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				http.Error(w, s.resolveLocale(r, nil).T("error.bad_form"), http.StatusBadRequest)
				return
			}
		}
		me, sess, ok := s.current(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		loc := s.resolveLocale(r, me)
		if r.Method == http.MethodPost && !csrfOK(r.FormValue("csrf"), sess.CSRF) {
			s.audit.Write(audit.Event{
				Result: "deny", Action: "csrf", ActorID: me.ID, Actor: me.Code, Target: r.URL.Path, Addr: remoteAddr(r),
			})
			http.Error(w, loc.T("error.csrf"), http.StatusBadRequest)
			return
		}
		if me.MustChangePassword && r.URL.Path != "/password" && r.URL.Path != "/logout" && r.URL.Path != "/theme" {
			http.Redirect(w, r, "/password", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), ctxPerson, me)
		ctx = context.WithValue(ctx, ctxSession, sess)
		ctx = context.WithValue(ctx, ctxLocale, loc)
		next(&sessionRefresher{ResponseWriter: w, s: s, ctx: r.Context(), sess: sess}, r.WithContext(ctx))
	}
}

// sessionRefresher は、応答のヘッダを送る直前にログインクッキーを書き直して有効期限を延ばします。
// リクエストの始めに書くと、パスワード変更やログアウトと同時に走っていた別のリクエストが、
// 読み始めた時点の古い世代のクッキーで新しいクッキーを上書きし、ログインが切れることがあります。
// そのため送る直前にログイン世代を読み直し、途中で変わっていれば書きません。
type sessionRefresher struct {
	http.ResponseWriter
	s       *Server
	ctx     context.Context
	sess    session
	checked bool
}

// WriteHeader は code を送る前に、ログインクッキーを書き直します。
func (w *sessionRefresher) WriteHeader(code int) {
	w.refresh()
	w.ResponseWriter.WriteHeader(code)
}

// Write は b を送る前に、ログインクッキーを書き直します。
func (w *sessionRefresher) Write(b []byte) (int, error) {
	w.refresh()
	return w.ResponseWriter.Write(b)
}

// Unwrap は http.ResponseController が元の ResponseWriter に届くようにします。
func (w *sessionRefresher) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// refresh は1回だけ、ログイン世代が変わっていなければクッキーを書き直します。
// ハンドラが自分でログインクッキーを書いた（パスワード変更やログアウト）ときは何もしません。
func (w *sessionRefresher) refresh() {
	if w.checked {
		return
	}
	w.checked = true
	for _, c := range w.Header().Values("Set-Cookie") {
		if strings.HasPrefix(c, "odysseus_session=") {
			return
		}
	}
	me, err := w.s.store.GetPerson(w.ctx, w.sess.PersonID)
	if err != nil || !me.Active || me.SessionVersion != w.sess.Ver {
		return
	}
	w.s.writeSession(w.ResponseWriter, me.ID, me.SessionVersion, w.sess.CSRF)
}

// requireAdmin は next の前に、ログインと管理者であることを確認します。
func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requireLogin(func(w http.ResponseWriter, r *http.Request) {
		if !personFrom(r).IsAdmin {
			s.auditEvent(r, "deny", "admin", "", r.URL.Path, "")
			http.Error(w, s.T(r, "error.admin_only"), http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// requireProjectCreator は next の前に、管理者または責任者権限があることを確認します。
func (s *Server) requireProjectCreator(next http.HandlerFunc) http.HandlerFunc {
	return s.requireLogin(func(w http.ResponseWriter, r *http.Request) {
		me := personFrom(r)
		if me == nil || (!me.IsAdmin && !me.IsManager) {
			s.auditEvent(r, "deny", "project_create", "", r.URL.Path, "")
			http.Error(w, s.T(r, "error.project_create_forbidden"), http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// requireProjectEditor は next の前に、管理者またはパスの案件の責任者であることを確認します。
func (s *Server) requireProjectEditor(next http.HandlerFunc) http.HandlerFunc {
	return s.requireLogin(func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.canManageProject(r.Context(), personFrom(r), r.PathValue("id"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !ok {
			s.auditEvent(r, "deny", "project_edit", r.PathValue("id"), "", "")
			http.Error(w, s.T(r, "error.project_edit_forbidden"), http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

// canManageProject は me が projectID を管理者として扱えるとき真です。
// グローバル管理者か、責任者権限を持ちその案件の責任者なら真です。
func (s *Server) canManageProject(ctx context.Context, me *store.Person, projectID string) (bool, error) {
	if me == nil || projectID == "" {
		return false, nil
	}
	if me.IsAdmin {
		return true, nil
	}
	if !me.IsManager {
		return false, nil
	}
	return s.store.IsProjectManager(ctx, projectID, me.ID)
}

// canCreateProject は me が案件を新規作成できるとき真です。
func canCreateProject(me *store.Person) bool {
	return me != nil && (me.IsAdmin || me.IsManager)
}

// personFrom は r に載っているログイン中の利用者を返します。未ログインなら nil です。
func personFrom(r *http.Request) *store.Person {
	p, _ := r.Context().Value(ctxPerson).(*store.Person)
	return p
}

// sessionFrom は r に載っているログイン情報を返します。
func sessionFrom(r *http.Request) session {
	sess, _ := r.Context().Value(ctxSession).(session)
	return sess
}

// current は r のクッキーから利用者とセッションを復元します。
// クッキーが無効、期限切れ、ログイン世代が古い（ログアウトやパスワード変更の前に発行した）、利用者が無効なら false です。
func (s *Server) current(r *http.Request) (*store.Person, session, bool) {
	c, err := r.Cookie("odysseus_session")
	if err != nil {
		return nil, session{}, false
	}
	sess, err := s.openSession(c.Value)
	if err != nil || sess.Exp < time.Now().Unix() {
		return nil, session{}, false
	}
	me, err := s.store.GetPerson(r.Context(), sess.PersonID)
	if err != nil || !me.Active || me.SessionVersion != sess.Ver {
		return nil, session{}, false
	}
	return &me, sess, true
}

// sessionTTL はログインクッキーの有効期間です。画面を操作するたびに、そこから数え直します。
const sessionTTL = 24 * time.Hour

// writeSession は personID のログインを w のクッキーに書きます。version は人材のログイン世代です。
// csrf が空なら新しい照合トークンを作ります。有効期限は sessionTTL です。
func (s *Server) writeSession(w http.ResponseWriter, personID string, version int64, csrf string) {
	if csrf == "" {
		csrf = newToken()
	}
	raw, err := json.Marshal(session{PersonID: personID, Ver: version, CSRF: csrf, Exp: time.Now().Add(sessionTTL).Unix()})
	if err != nil {
		return
	}
	mac := hmac.New(sha256.New, s.cfg.SessionKey)
	mac.Write(raw)
	value := base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	http.SetCookie(w, &http.Cookie{
		Name: "odysseus_session", Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL / time.Second),
	})
}

// clearSession は w に、ログインクッキーを消す指示を書きます。
func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: "odysseus_session", Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
}

// openSession は value（クッキーの値）を検証して中身を返します。署名が違えば error です。
func (s *Server) openSession(value string) (session, error) {
	rawPart, sigPart, ok := strings.Cut(value, ".")
	if !ok {
		return session{}, errors.New("format")
	}
	raw, err := base64.RawURLEncoding.DecodeString(rawPart)
	if err != nil {
		return session{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigPart)
	if err != nil {
		return session{}, err
	}
	mac := hmac.New(sha256.New, s.cfg.SessionKey)
	mac.Write(raw)
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return session{}, errors.New("signature")
	}
	var sess session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return session{}, err
	}
	return sess, nil
}

const (
	noticeOK    = "ok"
	noticeWarn  = "warn"
	noticeError = "error"
)

// setNotice は kind（ok / warn / error）と msg を、次の画面で一度だけ出す通知として w に書きます。
func (s *Server) setNotice(w http.ResponseWriter, kind, msg string) {
	http.SetCookie(w, &http.Cookie{
		Name: "odysseus_flash", Value: url.QueryEscape(kind + "|" + msg), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 120,
	})
}

// takeNotice は r の通知を読み、w でそのクッキーを消します。種類ごとに分けて返します。
func (s *Server) takeNotice(w http.ResponseWriter, r *http.Request) (flash, warn, errMsg string) {
	c, err := r.Cookie("odysseus_flash")
	if err != nil {
		return "", "", ""
	}
	http.SetCookie(w, &http.Cookie{
		Name: "odysseus_flash", Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
	raw, err := url.QueryUnescape(c.Value)
	if err != nil {
		return "", "", ""
	}
	kind, msg, ok := strings.Cut(raw, "|")
	if !ok {
		return raw, "", ""
	}
	switch kind {
	case noticeOK:
		return msg, "", ""
	case noticeWarn:
		return "", msg, ""
	case noticeError:
		return "", "", msg
	default:
		return raw, "", ""
	}
}

// redirect は path へ移動させます。msg が空でなければ、移動先で成功の通知を一度だけ出します。
func (s *Server) redirect(w http.ResponseWriter, r *http.Request, path, msg string) {
	if msg != "" {
		s.setNotice(w, noticeOK, msg)
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// redirectWarn は path へ移動させます。msg が空でなければ、移動先で警告を一度だけ出します。
func (s *Server) redirectWarn(w http.ResponseWriter, r *http.Request, path, msg string) {
	if msg != "" {
		s.setNotice(w, noticeWarn, msg)
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// page は titleKey の文を見出しにした、画面共通の情報を作ります。r の通知はここで消費します。
func (s *Server) page(w http.ResponseWriter, r *http.Request, titleKey string) base {
	flash, warn, errMsg := s.takeNotice(w, r)
	b := s.bare(r, titleKey)
	b.Flash, b.Warn, b.Error = flash, warn, errMsg
	return b
}

// bare は通知を読まずに、titleKey の文を見出しにした画面共通の情報を作ります。
func (s *Server) bare(r *http.Request, titleKey string) base {
	me := personFrom(r)
	loc := s.locale(r)
	// Path は言語を切り替えたあとに戻る画面です。GET はその URL のまま。
	// POST で入力エラーを出し直した画面は、同じパスの GET が同じ画面です（ログイン、パスワード、人材の編集）。
	// そうでない画面（人材の登録、案件の作成、実績、失敗）は、出す側で Path を直します。
	path := r.URL.Path
	if r.Method == http.MethodGet {
		path = r.URL.RequestURI()
	}
	return base{
		Title: loc.T(titleKey), CSRF: sessionFrom(r).CSRF, Theme: personTheme(me), Me: me,
		Lang: loc.Tag, Locales: s.texts.Locales(), Path: path,
	}
}

// loadTemplates は webDir の HTML を、loc の言語の関数で読みます。
// 開発モードではリクエストのたびに呼び、保存した変更をすぐ画面に出します。
func (s *Server) loadTemplates(loc *i18n.Locale) (*template.Template, error) {
	pattern := filepath.Join(s.webDir, "templates", "*.html")
	return template.New("").Funcs(s.funcs(loc)).ParseGlob(pattern)
}

// render は name のテンプレートを data で描画し、status の HTTP 状態で w に書きます。
// 言語は data の base（Lang）で選びます。無ければ既定の言語です。
func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	loc := s.texts.Default()
	if d, ok := data.(interface{ langTag() string }); ok {
		if l, ok := s.texts.Get(d.langTag()); ok {
			loc = l
		}
	}
	tmpl := s.tmpls[loc.Tag]
	if s.cfg.Dev {
		fresh, err := s.loadTemplates(loc)
		if err != nil {
			log.Printf("template reload: %v", err)
			http.Error(w, "template error", http.StatusInternalServerError)
			return
		}
		tmpl = fresh
	}
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

// fail は err をログに残し、w には想定外の失敗として赤い通知だけ返します。SQL の中身は画面に出しません。
// 文言は r の利用者の言語です。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("error: %v", err)
	b := s.bare(r, "error.title")
	b.Error = s.T(r, "error.failed")
	b.CSRF, b.Me, b.Theme = "", nil, defaultTheme
	if r.Method != http.MethodGet {
		b.Path = "/"
	}
	s.render(w, http.StatusInternalServerError, "failure", b)
}

// initialHint は初期パスワードのファイルが残っているとき、ログイン画面用の案内を loc の言語で返します。
func (s *Server) initialHint(loc *i18n.Locale) string {
	if _, err := os.Stat(filepath.Join(s.cfg.DataDir, "initial-admin.txt")); err == nil {
		return loc.T("login.initial_hint")
	}
	return ""
}

// formatYenPtr は n が nil なら loc の言語で「未設定」、そうでなければ円の表記を返します。
func formatYenPtr(loc *i18n.Locale, n *int64) string {
	if n == nil {
		return loc.T("common.unset")
	}
	return calc.FormatYen(*n)
}

// formatNumberPtr は n が nil なら空文字、そうでなければ桁区切り付きの数字を返します。金額入力欄の再表示に使います。
func formatNumberPtr(n *int64) string {
	if n == nil {
		return ""
	}
	return calc.FormatComma(*n)
}

// statusLabel は status（planning、active、closed）を loc の言語の名前にします。
func statusLabel(loc *i18n.Locale, status string) string {
	switch status {
	case "planning", "active", "closed":
		return loc.T("status." + status)
	default:
		return status
	}
}

// csrfOK は got（フォームの値）と want（セッションの値）が一致するかを、比較時間を揃えて判定します。
func csrfOK(got, want string) bool {
	if got == "" || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// newToken はログインとフォーム照合に使う、推測しにくい文字列を返します。
func newToken() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}
