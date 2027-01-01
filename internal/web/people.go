package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"odysseus/internal/calc"
	"odysseus/internal/store"
)

// personListPage は人材の一覧です。
type personListPage struct {
	base
	People []personView
}

// personView は一覧の1行です。RoleName は表示日時点で有効な、いちばん新しい単価の役割です。
// 同じ適用開始日に複数あるときは、単価が最も高い役割です。
type personView struct {
	store.Person
	RoleName string
}

// personPage は人材の登録と編集です。IsNew が真のときは単価欄を出しません。
type personPage struct {
	base
	Person store.Person
	Rates  []store.Rate
	Roles  []store.Role
	IsNew  bool
}

// handlePeople は人材の一覧を出します。役割は、表示日時点で有効な最新の単価から付けます。
// 同じ適用開始日なら、単価が最も高い役割です。
func (s *Server) handlePeople(w http.ResponseWriter, r *http.Request) {
	people, err := s.store.ListPeople(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	roles, err := s.store.LatestRoleNames(r.Context(), time.Now().Format("2006-01-02"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]personView, len(people))
	for i, person := range people {
		views[i] = personView{Person: person, RoleName: roles[person.ID]}
	}
	s.render(w, http.StatusOK, "people", personListPage{base: s.page(w, r, "people.title"), People: views})
}

// handlePersonNew は空の人材登録画面を出します。初期状態は有効です。
func (s *Server) handlePersonNew(w http.ResponseWriter, r *http.Request) {
	s.render(w, http.StatusOK, "person_form", personPage{
		base: s.page(w, r, "people.new_title"), IsNew: true, Person: store.Person{Active: true},
	})
}

// handlePersonCreate はフォームの人材を登録し、単価を続けて入れる編集画面へ移します。
func (s *Server) handlePersonCreate(w http.ResponseWriter, r *http.Request) {
	in, msg := s.readPerson(r, true)
	if msg == "" {
		person, err := s.store.InsertPerson(r.Context(), in)
		if err == nil {
			s.auditEvent(r, "ok", "person_create", person.ID, person.Code, personFlagsDetail(person.IsAdmin, person.IsManager, person.Active))
			s.redirect(w, r, "/people/"+person.ID, s.T(r, "people.created"))
			return
		}
		if !errors.Is(err, store.ErrConflict) {
			s.fail(w, r, err)
			return
		}
		msg = s.T(r, "people.code_conflict")
	}
	// 出し直した登録画面で言語を切り替えたら、空の登録画面へ戻す。
	b := warnBase(s.page(w, r, "people.new_title"), msg)
	b.Path = "/people/new"
	s.render(w, http.StatusBadRequest, "person_form", personPage{base: b, IsNew: true, Person: postedPerson(in)})
}

// handlePersonEdit はパスの人材 ID の編集画面を出します。
func (s *Server) handlePersonEdit(w http.ResponseWriter, r *http.Request) {
	page, ok := s.loadPerson(w, r)
	if !ok {
		return
	}
	s.render(w, http.StatusOK, "person_form", page)
}

// handlePersonUpdate はパスの人材をフォームの内容で更新します。自分自身は無効にできません。
func (s *Server) handlePersonUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	in, msg := s.readPerson(r, false)
	if msg != "" {
		s.renderPersonError(w, r, id, in, msg)
		return
	}
	if id == personFrom(r).ID && !in.Active {
		s.renderPersonError(w, r, id, in, s.T(r, "people.cannot_deactivate_self"))
		return
	}
	before, err := s.store.GetPerson(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	if err := s.store.UpdatePerson(r.Context(), id, in); err != nil {
		switch {
		case errors.Is(err, store.ErrConflict):
			s.renderPersonError(w, r, id, in, s.T(r, "people.code_conflict"))
		case errors.Is(err, store.ErrLastAdmin):
			s.renderPersonError(w, r, id, in, s.T(r, "people.last_admin"))
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		default:
			s.fail(w, r, err)
		}
		return
	}
	detail := personUpdateDetail(before, in)
	s.auditEvent(r, "ok", "person_update", id, in.Code, detail)
	if in.Password != "" {
		s.auditEvent(r, "ok", "password_reset", id, in.Code, "")
	}
	s.redirect(w, r, "/people/"+id, s.T(r, "flash.saved"))
}

// personUpdateDetail は人材更新の監査ログ向けに、権限と在籍の変化を短くまとめます。
func personUpdateDetail(before store.Person, in store.NewPerson) string {
	var parts []string
	if before.IsAdmin != in.IsAdmin {
		if in.IsAdmin {
			parts = append(parts, "admin_on")
		} else {
			parts = append(parts, "admin_off")
		}
	}
	if before.IsManager != in.IsManager {
		if in.IsManager {
			parts = append(parts, "manager_on")
		} else {
			parts = append(parts, "manager_off")
		}
	}
	if before.Active != in.Active {
		if in.Active {
			parts = append(parts, "active")
		} else {
			parts = append(parts, "inactive")
		}
	}
	if before.Code != in.Code {
		parts = append(parts, "code_from="+before.Code)
	}
	return strings.Join(parts, ",")
}

// personFlagsDetail は人材追加時の管理者・責任者・在籍を監査ログ向けにまとめます。
func personFlagsDetail(admin, manager, active bool) string {
	var parts []string
	if admin {
		parts = append(parts, "admin")
	}
	if manager {
		parts = append(parts, "manager")
	}
	if active {
		parts = append(parts, "active")
	} else {
		parts = append(parts, "inactive")
	}
	return strings.Join(parts, ",")
}

// handlePersonDelete は、確認用に入力したユーザーコードが一致したときだけ削除します。
func (s *Server) handlePersonDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == personFrom(r).ID {
		s.redirectWarn(w, r, "/people/"+id, s.T(r, "people.cannot_delete_self"))
		return
	}
	person, err := s.store.GetPerson(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if formText(r, "confirm_code") != person.Code {
		s.redirectWarn(w, r, "/people/"+id, s.T(r, "people.delete_code_mismatch"))
		return
	}
	if err := s.store.DeletePerson(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrInUse) {
			s.redirectWarn(w, r, "/people/"+id, s.T(r, "people.in_use"))
			return
		}
		if errors.Is(err, store.ErrLastAdmin) {
			s.redirectWarn(w, r, "/people/"+id, s.T(r, "people.last_admin_delete"))
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "person_delete", person.ID, person.Code, "")
	s.redirect(w, r, "/people", s.T(r, "flash.deleted"))
}

// handleRateCreate はパスの人材に、役割、適用開始日、時間単価・月間単価を追加します。
func (s *Server) handleRateCreate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	person, err := s.store.GetPerson(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	date, msg := normalizeDate(s.locale(r), r.FormValue("from_date"), true)
	hourly, herr := calc.ParseYen(r.FormValue("hourly_yen"))
	if herr != nil {
		msg = firstMsg(msg, s.T(r, "rates.hourly_invalid"))
	}
	monthly, merr := calc.ParseYen(r.FormValue("monthly_yen"))
	if merr != nil {
		msg = firstMsg(msg, s.T(r, "rates.monthly_invalid"))
	}
	if hourly == nil && monthly == nil {
		msg = firstMsg(msg, s.T(r, "rates.amount_required"))
	}
	roleID := formText(r, "role_id")
	if roleID == "" {
		msg = firstMsg(msg, s.T(r, "rates.role_required"))
	}
	if msg != "" {
		s.redirectWarn(w, r, "/people/"+id, msg)
		return
	}
	created, err := s.store.InsertRate(r.Context(), store.Rate{
		PersonID: id, RoleID: roleID, FromDate: date, HourlyYen: hourly, MonthlyYen: monthly,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/people/"+id, s.T(r, "rates.conflict"))
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "rate_create", created.ID, person.Code, date+" role="+roleID)
	s.redirect(w, r, "/people/"+id, s.T(r, "rates.created"))
}

// handleRateDelete はパスの人材に属する単価を削除します。
func (s *Server) handleRateDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rateID := r.PathValue("rateID")
	rate, ok := s.findRate(r, id, rateID)
	if err := s.store.DeleteRate(r.Context(), id, rateID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	detail := ""
	if ok {
		detail = rate.FromDate + " " + rate.RoleName
	}
	personCode := id
	if p, err := s.store.GetPerson(r.Context(), id); err == nil {
		personCode = p.Code
	}
	s.auditEvent(r, "ok", "rate_delete", rateID, personCode, detail)
	s.redirect(w, r, "/people/"+id, s.T(r, "rates.deleted"))
}

// findRate は personID の単価から rateID を探します。無ければ false です。
func (s *Server) findRate(r *http.Request, personID, rateID string) (store.Rate, bool) {
	rates, err := s.store.ListRates(r.Context(), personID)
	if err != nil {
		return store.Rate{}, false
	}
	for _, rate := range rates {
		if rate.ID == rateID {
			return rate, true
		}
	}
	return store.Rate{}, false
}

// loadPerson はパスの人材と、その単価、役割一覧を読みます。無ければ 404 で false です。
func (s *Server) loadPerson(w http.ResponseWriter, r *http.Request) (personPage, bool) {
	person, err := s.store.GetPerson(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return personPage{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return personPage{}, false
	}
	rates, err := s.store.ListRates(r.Context(), person.ID)
	if err != nil {
		s.fail(w, r, err)
		return personPage{}, false
	}
	roles, err := s.store.ListRoles(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return personPage{}, false
	}
	return personPage{base: s.page(w, r, "people.edit_title"), Person: person, Rates: rates, Roles: roles}, true
}

// renderPersonError は id の編集画面を、in の入力内容と msg の警告で描き直します。
func (s *Server) renderPersonError(w http.ResponseWriter, r *http.Request, id string, in store.NewPerson, msg string) {
	page, ok := s.loadPerson(w, r)
	if !ok {
		return
	}
	page.Warn = msg
	page.Person.Code = in.Code
	page.Person.Name = in.Name
	page.Person.NameKana = in.NameKana
	page.Person.Remarks = in.Remarks
	page.Person.IsAdmin = in.IsAdmin
	page.Person.IsManager = in.IsManager
	page.Person.Active = in.Active
	page.Person.ID = id
	s.render(w, http.StatusBadRequest, "person_form", page)
}

// readPerson は r のフォームを人材の入力にします。
// passwordRequired が真のときはパスワード必須です。エラーがあればメッセージを返します。
func (s *Server) readPerson(r *http.Request, passwordRequired bool) (store.NewPerson, string) {
	in := store.NewPerson{
		Code: formText(r, "code"), Name: formText(r, "name"), NameKana: formText(r, "name_kana"),
		Password: r.FormValue("password"), Remarks: formText(r, "remarks"),
		IsAdmin: checkbox(r, "is_admin"), IsManager: checkbox(r, "is_manager"), Active: checkbox(r, "active"),
	}
	var msg string
	if in.Code == "" {
		msg = s.T(r, "people.code_required")
	}
	msg = firstMsg(msg, limitRunes(s.locale(r), in.Code, s.T(r, "login.code"), 32))
	if in.Name == "" {
		msg = firstMsg(msg, s.T(r, "people.name_required"))
	}
	msg = firstMsg(msg, limitRunes(s.locale(r), in.Name, s.T(r, "people.family_name"), 128))
	msg = firstMsg(msg, limitRunes(s.locale(r), in.NameKana, s.T(r, "people.given_name"), 128))
	msg = firstMsg(msg, limitRunes(s.locale(r), in.Remarks, s.T(r, "common.remarks"), 1000))
	msg = firstMsg(msg, passwordIssue(s.locale(r), in.Password, passwordRequired))
	return in, msg
}

// postedPerson は in を、登録に失敗した画面へ戻す表示用の人材にします。パスワードは含めません。
func postedPerson(in store.NewPerson) store.Person {
	return store.Person{
		Code: in.Code, Name: in.Name, NameKana: in.NameKana, Remarks: in.Remarks,
		IsAdmin: in.IsAdmin, IsManager: in.IsManager, Active: in.Active,
	}
}

// warnBase は b に msg を警告として載せたコピーを返します。
func warnBase(b base, msg string) base {
	b.Warn = msg
	return b
}
