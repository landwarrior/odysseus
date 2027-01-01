package web

import (
	"errors"
	"net/http"

	"odysseus/internal/schedule"
	"odysseus/internal/store"
)

// rolePage は役割の追加と、登録済み役割の編集です。
type rolePage struct {
	base
	Roles []roleView
}

// roleView は一覧の1行です。Position は上から数えた位置です。
type roleView struct {
	store.Role
	Position int
	First    bool
	Last     bool
}

// processPage は工程の追加と、登録済み工程の編集です。
type processPage struct {
	base
	Processes   []processView
	Colors      []string
	ColorLabels map[string]string
}

// processView は一覧の1行です。Position は上から数えた位置です。
type processView struct {
	store.Process
	Position int
	First    bool
	Last     bool
}

// handleRoles は役割の追加欄と、上から順に並んだ登録済み役割を出します。
func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.store.ListRoles(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]roleView, len(roles))
	for i, role := range roles {
		views[i] = roleView{
			Role: role, Position: i + 1,
			First: i == 0, Last: i == len(roles)-1,
		}
	}
	s.render(w, http.StatusOK, "roles", rolePage{base: s.page(w, r, "roles.title"), Roles: views})
}

// handleRoleCreate はフォームの役割を、一覧の一番下に追加します。
func (s *Server) handleRoleCreate(w http.ResponseWriter, r *http.Request) {
	role, msg := s.readRole(r)
	if msg != "" {
		s.redirectWarn(w, r, "/roles", msg)
		return
	}
	existing, err := s.store.ListRoles(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var maxOrder int64
	for _, item := range existing {
		if item.SortOrder > maxOrder {
			maxOrder = item.SortOrder
		}
	}
	role.SortOrder = maxOrder + 10
	created, err := s.store.InsertRole(r.Context(), role)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/roles", s.T(r, "roles.name_conflict"))
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "role_create", created.ID, created.Name, "")
	s.redirect(w, r, "/roles", s.T(r, "flash.saved"))
}

// handleRoleUpdate はパスの役割の名前と有効フラグを更新します。並び順は変えません。
func (s *Server) handleRoleUpdate(w http.ResponseWriter, r *http.Request) {
	role, msg := s.readRole(r)
	if msg != "" {
		s.redirectWarn(w, r, "/roles", msg)
		return
	}
	current, err := s.findRole(r, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	role.ID = current.ID
	role.SortOrder = current.SortOrder
	if err := s.store.UpdateRole(r.Context(), role); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/roles", s.T(r, "roles.name_conflict"))
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "role_update", role.ID, role.Name, "")
	s.redirect(w, r, "/roles", s.T(r, "flash.saved"))
}

// handleRoleDelete はパスの役割を、参照が無ければ削除します。
func (s *Server) handleRoleDelete(w http.ResponseWriter, r *http.Request) {
	role, findErr := s.findRole(r, r.PathValue("id"))
	if err := s.store.DeleteRole(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrInUse) {
			s.redirectWarn(w, r, "/roles", s.T(r, "roles.in_use"))
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	name := ""
	if findErr == nil {
		name = role.Name
	}
	s.auditEvent(r, "ok", "role_delete", r.PathValue("id"), name, "")
	s.redirect(w, r, "/roles", s.T(r, "flash.deleted"))
}

// handleRoleMove はパスの役割を、direction が up なら上へ、down なら下へ一つ動かします。
func (s *Server) handleRoleMove(w http.ResponseWriter, r *http.Request) {
	direction := formText(r, "direction")
	moved, err := s.store.MoveRole(r.Context(), r.PathValue("id"), direction)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !moved {
		s.redirect(w, r, "/roles", "")
		return
	}
	s.auditEvent(r, "ok", "role_move", r.PathValue("id"), "", direction)
	s.redirect(w, r, "/roles", s.T(r, "flash.reordered"))
}

// readRole は r のフォームから、役割の名前と有効フラグを読みます。並び順は含みません。
func (s *Server) readRole(r *http.Request) (store.Role, string) {
	role := store.Role{Name: formText(r, "name"), Active: checkbox(r, "active")}
	if role.Name == "" {
		return role, s.T(r, "validate.name_required")
	}
	if msg := limitRunes(s.locale(r), role.Name, s.T(r, "common.name"), 32); msg != "" {
		return role, msg
	}
	return role, ""
}

// findRole は id の役割を、現在の並び順のまま返します。
func (s *Server) findRole(r *http.Request, id string) (store.Role, error) {
	roles, err := s.store.ListRoles(r.Context())
	if err != nil {
		return store.Role{}, err
	}
	for _, role := range roles {
		if role.ID == id {
			return role, nil
		}
	}
	return store.Role{}, store.ErrNotFound
}

// handleProcesses は工程の追加欄と、上から順に並んだ登録済み工程を出します。
func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	processes, err := s.store.ListProcesses(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]processView, len(processes))
	for i, process := range processes {
		views[i] = processView{
			Process: process, Position: i + 1,
			First: i == 0, Last: i == len(processes)-1,
		}
	}
	s.render(w, http.StatusOK, "processes", processPage{
		base: s.page(w, r, "processes.title"), Processes: views,
		Colors: schedule.PhaseColors, ColorLabels: s.colorLabels(r),
	})
}

// handleProcessCreate はフォームの工程を、一覧の一番下に追加します。
func (s *Server) handleProcessCreate(w http.ResponseWriter, r *http.Request) {
	process, msg := s.readProcess(r)
	if msg != "" {
		s.redirectWarn(w, r, "/processes", msg)
		return
	}
	existing, err := s.store.ListProcesses(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var maxOrder int64
	for _, item := range existing {
		if item.SortOrder > maxOrder {
			maxOrder = item.SortOrder
		}
	}
	process.SortOrder = maxOrder + 10
	created, err := s.store.InsertProcess(r.Context(), process)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/processes", s.T(r, "processes.name_conflict"))
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "process_create", created.ID, created.Name, "")
	s.redirect(w, r, "/processes", s.T(r, "flash.saved"))
}

// handleProcessUpdate はパスの工程の名前と有効フラグを更新します。並び順は変えません。
func (s *Server) handleProcessUpdate(w http.ResponseWriter, r *http.Request) {
	process, msg := s.readProcess(r)
	if msg != "" {
		s.redirectWarn(w, r, "/processes", msg)
		return
	}
	current, err := s.findProcess(r, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	process.ID = current.ID
	process.SortOrder = current.SortOrder
	if err := s.store.UpdateProcess(r.Context(), process); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/processes", s.T(r, "processes.name_conflict"))
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "process_update", process.ID, process.Name, "")
	s.redirect(w, r, "/processes", s.T(r, "flash.saved"))
}

// handleProcessMove はパスの工程を、direction が up なら上へ、down なら下へ一つ動かします。
func (s *Server) handleProcessMove(w http.ResponseWriter, r *http.Request) {
	direction := formText(r, "direction")
	moved, err := s.store.MoveProcess(r.Context(), r.PathValue("id"), direction)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !moved {
		s.redirect(w, r, "/processes", "")
		return
	}
	s.auditEvent(r, "ok", "process_move", r.PathValue("id"), "", direction)
	s.redirect(w, r, "/processes", s.T(r, "flash.reordered"))
}

// handleProcessDelete はパスの工程を、案件で使われていなければ削除します。
func (s *Server) handleProcessDelete(w http.ResponseWriter, r *http.Request) {
	process, findErr := s.findProcess(r, r.PathValue("id"))
	if err := s.store.DeleteProcess(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrInUse) {
			s.redirectWarn(w, r, "/processes", s.T(r, "processes.in_use"))
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	name := ""
	if findErr == nil {
		name = process.Name
	}
	s.auditEvent(r, "ok", "process_delete", r.PathValue("id"), name, "")
	s.redirect(w, r, "/processes", s.T(r, "flash.deleted"))
}

// colorLabels は背景色の名前を、r の表示言語で返します。キーは色の値（cyan など）です。
func (s *Server) colorLabels(r *http.Request) map[string]string {
	loc := s.locale(r)
	labels := make(map[string]string, len(schedule.PhaseColors))
	for _, color := range schedule.PhaseColors {
		labels[color] = loc.T("color." + color)
	}
	return labels
}

// readProcess は r のフォームから、工程の名前、有効フラグ、背景色を読みます。並び順は含みません。
func (s *Server) readProcess(r *http.Request) (store.Process, string) {
	process := store.Process{
		Name: formText(r, "name"), Active: checkbox(r, "active"),
		Color: schedule.NormalizeColor(formText(r, "color")),
	}
	if process.Name == "" {
		return process, s.T(r, "validate.name_required")
	}
	if msg := limitRunes(s.locale(r), process.Name, s.T(r, "common.name"), 32); msg != "" {
		return process, msg
	}
	return process, ""
}

// findProcess は id の工程を、現在の並び順のまま返します。
func (s *Server) findProcess(r *http.Request, id string) (store.Process, error) {
	processes, err := s.store.ListProcesses(r.Context())
	if err != nil {
		return store.Process{}, err
	}
	for _, process := range processes {
		if process.ID == id {
			return process, nil
		}
	}
	return store.Process{}, store.ErrNotFound
}
