package web

import (
	"errors"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"odysseus/internal/calc"
	"odysseus/internal/i18n"
	"odysseus/internal/report"
	"odysseus/internal/store"
)

// taskForm は工程下のタスク入力欄です。Days は人日表示です。
type taskForm struct {
	ID      string
	Name    string
	Remarks string
	Days    string
}

// lineForm は工程明細の入力欄です。Days はタスク合計の人日、Budget は円の文字列です。
type lineForm struct {
	ProcessID string
	Start     string
	End       string
	Days      string
	Budget    string
	Tasks     []taskForm
}

// managerOpt は案件責任者の候補1人です。Selected が真なら既に責任者です。
type managerOpt struct {
	ID       string
	Label    string
	Selected bool
}

// projectPage は案件の登録と編集です。IsNew が真のときは削除欄を出しません。
// CanManage は共通導線用、CanEditManagers が真のときだけ責任者の割当欄を出します。
type projectPage struct {
	base
	Project         store.Project
	Lines           []lineForm
	Processes       []store.Process
	Managers        []managerOpt
	CanManage       bool
	CanEditManagers bool
	IsNew           bool
	Status          string
}

// handleProjectNew は空の案件作成画面を出します。初期状態は進行中です。
func (s *Server) handleProjectNew(w http.ResponseWriter, r *http.Request) {
	s.renderProject(w, r, projectPage{
		base: s.page(w, r, "projects.new_title"), IsNew: true,
		Project: store.Project{Status: "active"}, Lines: []lineForm{{Tasks: []taskForm{{}}}},
	}, http.StatusOK)
}

// handleProjectCreate はフォームの案件と工程を登録し、編集画面へ移します。
// 作成者が責任者権限を持つときは、自分を案件責任者に必ず含めます。
func (s *Server) handleProjectCreate(w http.ResponseWriter, r *http.Request) {
	project, lines, forms, msg := s.readProject(r, "")
	me := personFrom(r)
	managerIDs := withDefaultManager(r.Form["manager_id"], me)
	failPage := projectPage{base: s.page(w, r, "projects.new_title"), Project: project, Lines: forms, IsNew: true}
	// 出し直した作成画面で言語を切り替えたら、一覧ではなく作成画面へ戻す。
	failPage.Path = "/projects/new"
	if msg != "" {
		s.renderProject(w, r, failPage, http.StatusBadRequest, msg)
		return
	}
	if msg := s.validateManagerIDs(r, managerIDs); msg != "" {
		s.renderProject(w, r, failPage, http.StatusBadRequest, msg)
		return
	}
	id, err := s.store.SaveProjectAll(r.Context(), project, lines, s.projectTasks(forms), managerIDs)
	if err != nil {
		if msg := projectSaveWarning(s.locale(r), err); msg != "" {
			s.renderProject(w, r, failPage, http.StatusBadRequest, msg)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "project_create", id, project.Code, s.managerListDetail(r, managerIDs))
	s.redirect(w, r, "/projects/"+id, s.T(r, "flash.saved"))
}

// withDefaultManager は me が責任者権限を持つとき、ids に me.ID を足して返します。
func withDefaultManager(ids []string, me *store.Person) []string {
	if me == nil || !me.IsManager {
		return ids
	}
	for _, id := range ids {
		if id == me.ID {
			return ids
		}
	}
	return append(append([]string{}, ids...), me.ID)
}

// validateManagerIDs は責任者候補が責任者権限を持つか確認します。
// 無効な人材でも権限があれば可です（一時無効のあと復帰できるように登録を残すため）。
// 問題があればメッセージ、なければ空です。
func (s *Server) validateManagerIDs(r *http.Request, personIDs []string) string {
	if len(personIDs) == 0 {
		return ""
	}
	people, err := s.store.ListPeople(r.Context())
	if err != nil {
		return s.T(r, "projects.manager_check_failed")
	}
	ok := map[string]bool{}
	for _, p := range people {
		if p.IsManager {
			ok[p.ID] = true
		}
	}
	for _, id := range personIDs {
		if id == "" {
			continue
		}
		if !ok[id] {
			return s.T(r, "projects.manager_not_allowed")
		}
	}
	return ""
}

// handleProjectEdit はパスの案件の編集画面を出します。
func (s *Server) handleProjectEdit(w http.ResponseWriter, r *http.Request) {
	project, lines, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	forms, err := s.lineFormsWithTasks(r, project.ID, lines)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderProject(w, r, projectPage{
		base: s.page(w, r, "projects.edit_title"), Project: project, Lines: forms, CanManage: true,
	}, http.StatusOK)
}

// handleProjectUpdate はパスの案件をフォームの内容で更新します。
// 責任者の割当は、管理者またはその案件を編集できる責任者が変えられます。
func (s *Server) handleProjectUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	project, lines, forms, msg := s.readProject(r, id)
	page := projectPage{base: s.page(w, r, "projects.edit_title"), Project: project, Lines: forms, CanManage: true}
	if msg != "" {
		s.renderProject(w, r, page, http.StatusBadRequest, msg)
		return
	}
	managerIDs := r.Form["manager_id"]
	if msg := s.validateManagerIDs(r, managerIDs); msg != "" {
		s.renderProject(w, r, page, http.StatusBadRequest, msg)
		return
	}
	beforeManagers, err := s.store.ListProjectManagerIDs(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.store.SaveProjectAll(r.Context(), project, lines, s.projectTasks(forms), managerIDs); err != nil {
		if msg := projectSaveWarning(s.locale(r), err); msg != "" {
			s.renderProject(w, r, page, http.StatusBadRequest, msg)
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	detail := "manager_unknown"
	afterManagers, err := s.store.ListProjectManagerIDs(r.Context(), id)
	if err != nil {
		log.Printf("案件更新後の責任者を読めません (%s): %v", id, err)
	} else {
		detail = s.managerChangeDetail(r, beforeManagers, afterManagers)
	}
	s.auditEvent(r, "ok", "project_update", id, project.Code, detail)
	s.redirect(w, r, "/projects/"+id, s.T(r, "flash.saved"))
}

// managerListDetail は案件作成時の責任者を監査ログ向けにまとめます。いなければ空です。
func (s *Server) managerListDetail(r *http.Request, ids []string) string {
	var codes []string
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		codes = append(codes, s.personCodeOrID(r, id))
	}
	if len(codes) == 0 {
		return ""
	}
	return "managers=" + strings.Join(codes, ",")
}

// managerChangeDetail は案件責任者の増減を監査ログ向けにまとめます。変化が無ければ空です。
func (s *Server) managerChangeDetail(r *http.Request, before, after []string) string {
	beforeSet := map[string]bool{}
	afterSet := map[string]bool{}
	for _, id := range before {
		beforeSet[id] = true
	}
	for _, id := range after {
		afterSet[id] = true
	}
	var parts []string
	for _, id := range after {
		if !beforeSet[id] {
			parts = append(parts, "manager_add="+s.personCodeOrID(r, id))
		}
	}
	for _, id := range before {
		if !afterSet[id] {
			parts = append(parts, "manager_remove="+s.personCodeOrID(r, id))
		}
	}
	return strings.Join(parts, ",")
}

// personCodeOrID は personID のユーザーコードを返します。読めなければ ID のままです。
func (s *Server) personCodeOrID(r *http.Request, personID string) string {
	p, err := s.store.GetPerson(r.Context(), personID)
	if err != nil {
		return personID
	}
	return p.Code
}

// projectCodeOrID は projectID の案件番号を返します。読めなければ ID のままです。
func (s *Server) projectCodeOrID(r *http.Request, projectID string) string {
	p, err := s.store.GetProject(r.Context(), projectID)
	if err != nil {
		return projectID
	}
	return p.Code
}

// handleProjectDelete は、確認用のプロジェクト番号が一致したときだけ案件を削除します。
func (s *Server) handleProjectDelete(w http.ResponseWriter, r *http.Request) {
	project, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if formText(r, "confirm_code") != project.Code {
		s.redirectWarn(w, r, "/projects/"+project.ID, s.T(r, "projects.delete_code_mismatch"))
		return
	}
	if err := s.store.DeleteProject(r.Context(), project.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "project_delete", project.ID, project.Code, "")
	s.redirect(w, r, "/projects", s.T(r, "flash.deleted"))
}

// loadProject はパスの案件と工程明細を読みます。無ければ 404 で false です。
func (s *Server) loadProject(w http.ResponseWriter, r *http.Request) (store.Project, []store.ProcessLine, bool) {
	project, err := s.store.GetProject(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return store.Project{}, nil, false
	}
	if err != nil {
		s.fail(w, r, err)
		return store.Project{}, nil, false
	}
	lines, err := s.store.ListProcessLines(r.Context(), project.ID)
	if err != nil {
		s.fail(w, r, err)
		return store.Project{}, nil, false
	}
	return project, lines, true
}

// readProject は r のフォームを案件と工程にします。id は更新時の案件 ID で、新規なら空です。
// 4 つ目の戻り値は、入力エラーのメッセージです。正常なら空です。
func (s *Server) readProject(r *http.Request, id string) (store.Project, []store.LineWrite, []lineForm, string) {
	project := store.Project{
		ID: id, Code: formText(r, "code"), Name: formText(r, "name"), Status: formText(r, "status"),
	}
	var msg string
	if project.Code == "" {
		msg = s.T(r, "projects.code_required")
	} else if m := limitRunes(s.locale(r), project.Code, s.T(r, "projects.code"), 32); m != "" {
		msg = m
	}
	if project.Name == "" {
		msg = firstMsg(msg, s.T(r, "projects.name_required"))
	} else if m := limitRunes(s.locale(r), project.Name, s.T(r, "projects.name"), 128); m != "" {
		msg = firstMsg(msg, m)
	}
	if !validStatus(project.Status) {
		msg = firstMsg(msg, s.T(r, "projects.bad_status"))
	}
	start, m := normalizeDate(s.locale(r), r.FormValue("start_date"), false)
	msg = firstMsg(msg, m)
	end, m := normalizeDate(s.locale(r), r.FormValue("end_date"), false)
	msg = firstMsg(msg, m)
	msg = firstMsg(msg, dateOrder(s.locale(r), start, end, s.T(r, "common.start_date"), s.T(r, "common.end_date")))
	project.StartDate, project.EndDate = start, end
	order, err := calc.ParseYen(r.FormValue("order_amount"))
	if err != nil {
		msg = firstMsg(msg, s.T(r, "projects.order_invalid"))
	}
	project.OrderAmount = order

	forms := readLineForms(r)
	processes, perr := s.store.ListProcesses(r.Context())
	if perr != nil {
		return project, nil, forms, s.T(r, "projects.process_load_failed")
	}
	allowed := map[string]store.Process{}
	for _, process := range processes {
		allowed[process.ID] = process
	}
	seen := map[string]bool{}
	var lines []store.LineWrite
	for i := range forms {
		form := &forms[i]
		emptyLine := form.ProcessID == "" && form.Start == "" && form.End == "" && form.Budget == "" && !hasTaskInput(form.Tasks)
		if emptyLine {
			continue
		}
		if form.ProcessID == "" {
			msg = firstMsg(msg, s.T(r, "projects.process_required"))
			continue
		}
		process, ok := allowed[form.ProcessID]
		if !ok {
			msg = firstMsg(msg, s.T(r, "projects.bad_process"))
			continue
		}
		if seen[form.ProcessID] {
			msg = firstMsg(msg, s.T(r, "projects.duplicate_process"))
			continue
		}
		seen[form.ProcessID] = true
		ls, m := normalizeDate(s.locale(r), form.Start, false)
		msg = firstMsg(msg, m)
		le, m := normalizeDate(s.locale(r), form.End, false)
		msg = firstMsg(msg, m)
		msg = firstMsg(msg, dateOrder(s.locale(r), ls, le, s.T(r, "validate.process_start_date", "process", process.Name), s.T(r, "common.end_date")))
		budget, berr := calc.ParseYen(form.Budget)
		if berr != nil {
			msg = firstMsg(msg, s.T(r, "projects.budget_invalid"))
		}
		var taskSum int64
		for _, task := range form.Tasks {
			if stringsTrim(task.Name) == "" {
				// 名前だけ空の行を黙って捨てると、見積や備考が消えたことに気付けない。
				if hasTaskInput([]taskForm{task}) {
					msg = firstMsg(msg, s.T(r, "projects.task_name_required"))
				}
				continue
			}
			if m := limitRunes(s.locale(r), stringsTrim(task.Name), s.T(r, "projects.task_name"), 128); m != "" {
				msg = firstMsg(msg, m)
			}
			if m := limitRunes(s.locale(r), stringsTrim(task.Remarks), s.T(r, "projects.task_remarks"), 500); m != "" {
				msg = firstMsg(msg, m)
			}
			taskMinutes, tm := parseOptionalPersonDays(s.locale(r), task.Days, s.cfg.StandardMinutes)
			msg = firstMsg(msg, tm)
			if taskMinutes > 100000*60 {
				msg = firstMsg(msg, s.T(r, "projects.task_estimate_too_large"))
			}
			taskSum += taskMinutes
		}
		if taskSum > 100000*60 {
			msg = firstMsg(msg, s.T(r, "projects.total_too_large"))
		}
		form.Days = calc.FormatPersonDays(taskSum, s.cfg.StandardMinutes)
		lines = append(lines, store.LineWrite{
			ProcessID: form.ProcessID, StartDate: ls, EndDate: le, PlannedMinutes: taskSum, BudgetYen: budget,
		})
	}
	if len(forms) == 0 {
		forms = []lineForm{{Tasks: []taskForm{{}}}}
	}
	return project, lines, forms, msg
}

// readLineForms は r の繰り返し項目を、画面の行の順にまとめます。
func readLineForms(r *http.Request) []lineForm {
	ids := r.Form["process_id"]
	starts := r.Form["line_start"]
	ends := r.Form["line_end"]
	days := r.Form["line_days"]
	budgets := r.Form["line_budget"]
	n := len(ids)
	if len(starts) > n {
		n = len(starts)
	}
	out := make([]lineForm, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, lineForm{
			ProcessID: at(ids, i), Start: at(starts, i), End: at(ends, i), Days: at(days, i), Budget: at(budgets, i),
			Tasks: []taskForm{{}},
		})
	}
	attachTasks(out, r)
	return out
}

// attachTasks は task_process_id の並びに合わせて、各工程行へタスクを載せます。
func attachTasks(lines []lineForm, r *http.Request) {
	processIDs := r.Form["task_process_id"]
	ids := r.Form["task_id"]
	names := r.Form["task_name"]
	remarks := r.Form["task_remarks"]
	days := r.Form["task_days"]
	if len(processIDs) == 0 {
		return
	}
	byProcess := map[string][]taskForm{}
	n := len(processIDs)
	for i := 0; i < n; i++ {
		pid := at(processIDs, i)
		if pid == "" {
			continue
		}
		byProcess[pid] = append(byProcess[pid], taskForm{
			ID: at(ids, i), Name: at(names, i), Remarks: at(remarks, i), Days: at(days, i),
		})
	}
	for i := range lines {
		if lines[i].ProcessID == "" {
			continue
		}
		if tasks, ok := byProcess[lines[i].ProcessID]; ok {
			lines[i].Tasks = tasks
		}
	}
}

// at は values の i 番目を返します。範囲外なら空文字です。
func at(values []string, i int) string {
	if i < 0 || i >= len(values) {
		return ""
	}
	return values[i]
}

// lineForms は lines を入力欄の文字列に戻します。空なら空行を1つ足します。
func (s *Server) lineForms(lines []store.ProcessLine) []lineForm {
	if len(lines) == 0 {
		return []lineForm{{Tasks: []taskForm{{}}}}
	}
	std := s.cfg.StandardMinutes
	out := make([]lineForm, 0, len(lines))
	for _, line := range lines {
		budget := ""
		if line.BudgetYen != nil {
			budget = calc.FormatComma(*line.BudgetYen)
		}
		out = append(out, lineForm{
			ProcessID: line.ProcessID, Start: line.StartDate, End: line.EndDate,
			Days: calc.FormatPersonDays(line.PlannedMinutes, std), Budget: budget,
			Tasks: []taskForm{{}},
		})
	}
	return out
}

// lineFormsWithTasks は工程明細に、保存済みタスクを載せて返します。
func (s *Server) lineFormsWithTasks(r *http.Request, projectID string, lines []store.ProcessLine) ([]lineForm, error) {
	forms := s.lineForms(lines)
	tasks, err := s.store.ListTasksByProject(r.Context(), projectID)
	if err != nil {
		return nil, err
	}
	std := s.cfg.StandardMinutes
	byProcess := map[string][]taskForm{}
	for _, task := range tasks {
		byProcess[task.ProcessID] = append(byProcess[task.ProcessID], taskForm{
			ID: task.ID, Name: task.Name, Remarks: task.Remarks, Days: calc.FormatPersonDays(task.PlannedMinutes, std),
		})
	}
	for i := range forms {
		if tasks, ok := byProcess[forms[i].ProcessID]; ok && len(tasks) > 0 {
			forms[i].Tasks = tasks
		}
	}
	return forms, nil
}

// projectTasks は forms の工程ごとのタスク欄を、保存用（工程マスタ ID → タスク）にまとめます。
// タスク欄が1つも無い工程は含めず、既存のタスクをそのまま残します。
func (s *Server) projectTasks(forms []lineForm) map[string][]store.TaskWrite {
	byProcess := map[string][]store.TaskWrite{}
	std := s.cfg.StandardMinutes
	for _, form := range forms {
		if form.ProcessID == "" {
			continue
		}
		var writes []store.TaskWrite
		for _, task := range form.Tasks {
			name := stringsTrim(task.Name)
			if name == "" {
				continue
			}
			minutes, _ := parseOptionalPersonDays(s.texts.Default(), task.Days, std)
			writes = append(writes, store.TaskWrite{
				ID: task.ID, Name: name, Remarks: stringsTrim(task.Remarks), PlannedMinutes: minutes,
			})
		}
		// 工程行にタスク欄があったものだけ置き換える（空ならその工程のタスクを消す）。
		if len(form.Tasks) > 0 {
			byProcess[form.ProcessID] = writes
		}
	}
	return byProcess
}

// projectSaveWarning は案件保存の err が利用者の入力で直せるものなら、その警告文を loc の言語で返します。そうでなければ空です。
func projectSaveWarning(loc *i18n.Locale, err error) string {
	if errors.Is(err, store.ErrConflict) {
		return loc.T("projects.code_conflict")
	}
	var task *store.TaskInUseError
	if errors.As(err, &task) {
		return loc.T("projects.task_has_time", "name", task.Name)
	}
	var used *store.InUseError
	if errors.As(err, &used) {
		return loc.T("projects.process_has_assignments", "name", used.Name)
	}
	return ""
}

// hasTaskInput は tasks に、名前・備考・見積のどれかが入った行があれば真です。
func hasTaskInput(tasks []taskForm) bool {
	for _, task := range tasks {
		if stringsTrim(task.Name) != "" || stringsTrim(task.Remarks) != "" || stringsTrim(task.Days) != "" {
			return true
		}
	}
	return false
}

func stringsTrim(s string) string {
	return strings.TrimSpace(s)
}

// renderProject は page を status で描画します。errs の先頭があれば、それを警告として出します。
func (s *Server) renderProject(w http.ResponseWriter, r *http.Request, page projectPage, status int, errs ...string) {
	if len(errs) > 0 {
		page.Warn = errs[0]
	}
	processes, err := s.store.ListProcesses(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.Processes = selectableProcesses(processes, page.Lines)
	me := personFrom(r)
	if !page.IsNew {
		page.CanManage = true
	}
	page.CanEditManagers = (page.IsNew && canCreateProject(me)) || page.CanManage
	var formSelected []string
	if r.Method == http.MethodPost {
		formSelected = r.Form["manager_id"]
	}
	managers, err := s.projectManagerOpts(r, page.Project.ID, page.IsNew, formSelected, me)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page.Managers = managers
	s.render(w, status, "project_form", page)
}

// projectManagerOpts は責任者権限を持つ人材を候補にします。
// selectedIDs があればそれを優先し、新規作成で未指定なら作成者（責任者権限あり）を選びます。
// 有効な責任者に加え、既に案件責任者で無効な人も「（無効）」付きで残します。
func (s *Server) projectManagerOpts(r *http.Request, projectID string, isNew bool, selectedIDs []string, me *store.Person) ([]managerOpt, error) {
	people, err := s.store.ListPeople(r.Context())
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	if selectedIDs != nil {
		for _, id := range selectedIDs {
			selected[id] = true
		}
		if isNew {
			for _, id := range withDefaultManager(nil, me) {
				selected[id] = true
			}
		}
	} else if projectID != "" {
		ids, err := s.store.ListProjectManagerIDs(r.Context(), projectID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			selected[id] = true
		}
	} else if isNew {
		for _, id := range withDefaultManager(nil, me) {
			selected[id] = true
		}
	}
	var out []managerOpt
	for _, p := range people {
		if !p.IsManager {
			continue
		}
		if !p.Active && !selected[p.ID] {
			continue
		}
		label := p.Code + " " + p.FullName()
		if !p.Active {
			label = s.T(r, "common.inactive_suffix", "label", label)
		}
		out = append(out, managerOpt{
			ID: p.ID, Label: label, Selected: selected[p.ID],
		})
	}
	return out, nil
}

// selectableProcesses は all のうち、有効な工程と、lines で既に選ばれている無効な工程を返します。
func selectableProcesses(all []store.Process, lines []lineForm) []store.Process {
	used := map[string]bool{}
	for _, line := range lines {
		if line.ProcessID != "" {
			used[line.ProcessID] = true
		}
	}
	var out []store.Process
	for _, process := range all {
		if process.Active || used[process.ID] {
			out = append(out, process)
		}
	}
	return out
}

// firstMsg は current が空でなければそれを、空なら next を返します。最初のエラーを残すためです。
func firstMsg(current, next string) string {
	if current != "" {
		return current
	}
	return next
}

// assignPage は案件の人材アサイン画面です。人材ごとに既存アサインをまとめ、追加は人→工程の順です。
type assignPage struct {
	base
	Project      store.Project
	CanManage    bool
	Groups       []assignPersonGroup
	Lines        []assignLineOpt
	People       []opt
	Roles        []opt
	DefaultStart string
	DefaultEnd   string
}

// assignPersonGroup は1人分の既存アサインです。
type assignPersonGroup struct {
	PersonID   string
	PersonCode string
	PersonName string
	Rows       []assignRow
}

// assignRow は既存アサイン1件と、役割の選択肢です。人材は見出し側なので行には出しません。
type assignRow struct {
	Assignment store.Assignment
	Roles      []opt
}

// assignLineOpt は追加フォームの工程1行です。Days は見積の人日表示です。
type assignLineOpt struct {
	ID    string
	Name  string
	Start string
	End   string
	Days  string
}

// opt はプルダウンの1件です。ID が送信値、Label が画面の文言です。
type opt struct {
	ID    string
	Label string
}

// handleAssign はパスの案件のアサイン画面を出します。
func (s *Server) handleAssign(w http.ResponseWriter, r *http.Request) {
	page, ok := s.prepareAssign(w, r)
	if !ok {
		return
	}
	s.render(w, http.StatusOK, "assign", page)
}

// prepareAssign はパスの案件のアサイン画面に必要なデータを集めます。
func (s *Server) prepareAssign(w http.ResponseWriter, r *http.Request) (assignPage, bool) {
	project, lines, ok := s.loadProject(w, r)
	if !ok {
		return assignPage{}, false
	}
	assignments, err := s.store.ListAssignmentsByProject(r.Context(), project.ID)
	if err != nil {
		s.fail(w, r, err)
		return assignPage{}, false
	}
	people, err := s.store.ListPeople(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return assignPage{}, false
	}
	roles, err := s.store.ListRoles(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return assignPage{}, false
	}
	byPerson := map[string][]store.Assignment{}
	var personOrder []string
	for _, a := range assignments {
		if _, ok := byPerson[a.PersonID]; !ok {
			personOrder = append(personOrder, a.PersonID)
		}
		byPerson[a.PersonID] = append(byPerson[a.PersonID], a)
	}
	sort.SliceStable(personOrder, func(i, j int) bool {
		a, b := byPerson[personOrder[i]][0], byPerson[personOrder[j]][0]
		if a.PersonCode != b.PersonCode {
			return a.PersonCode < b.PersonCode
		}
		return a.PersonName < b.PersonName
	})
	page := assignPage{
		base: s.page(w, r, "assign.title"), Project: project, CanManage: true,
		People: activePersonOpts(people), Roles: activeRoleOpts(roles),
		DefaultStart: project.StartDate, DefaultEnd: project.EndDate,
	}
	for _, personID := range personOrder {
		list := byPerson[personID]
		group := assignPersonGroup{
			PersonID: personID, PersonCode: list[0].PersonCode, PersonName: list[0].PersonName,
		}
		for _, a := range list {
			group.Rows = append(group.Rows, assignRow{
				Assignment: a, Roles: roleOpts(s.locale(r), roles, a),
			})
		}
		page.Groups = append(page.Groups, group)
	}
	for _, line := range lines {
		page.Lines = append(page.Lines, assignLineOpt{
			ID: line.ID, Name: line.ProcessName, Start: line.StartDate, End: line.EndDate,
			Days: calc.FormatPersonDays(line.PlannedMinutes, s.cfg.StandardMinutes),
		})
	}
	return page, true
}

// handleAssignCreate はフォームの人材を、選んだ工程へまとめて追加します。
func (s *Server) handleAssignCreate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	processIDs := r.Form["project_process_id"]
	if len(processIDs) == 0 {
		s.redirectWarn(w, r, "/projects/"+projectID+"/assign", s.T(r, "assign.process_required"))
		return
	}
	personID := formText(r, "person_id")
	rateKind := formText(r, "rate_kind")
	startRaw := r.FormValue("start_date")
	endRaw := r.FormValue("end_date")
	seen := map[string]bool{}
	var writes []store.AssignmentWrite
	for _, processID := range processIDs {
		if seen[processID] {
			continue
		}
		seen[processID] = true
		roleID := formText(r, "role_"+processID)
		if roleID == "" {
			roleID = formText(r, "role_id")
		}
		write, msg := s.readAssignmentValues(r, projectID, "", personID, processID, roleID, rateKind, startRaw, endRaw)
		if msg != "" {
			s.redirectWarn(w, r, "/projects/"+projectID+"/assign", msg)
			return
		}
		writes = append(writes, write)
	}
	existing, err := s.store.ListAssignmentsByProject(r.Context(), projectID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	taken := map[string]bool{}
	for _, a := range existing {
		if a.PersonID == personID {
			taken[a.ProjectProcessID] = true
		}
	}
	for _, write := range writes {
		if taken[write.ProjectProcessID] {
			s.redirectWarn(w, r, "/projects/"+projectID+"/assign", s.T(r, "assign.duplicate_person"))
			return
		}
	}
	created := 0
	for _, write := range writes {
		assignmentID, err := s.store.CreateAssignment(r.Context(), write)
		if err != nil {
			if errors.Is(err, store.ErrConflict) {
				s.redirectWarn(w, r, "/projects/"+projectID+"/assign", s.T(r, "assign.duplicate_person"))
				return
			}
			s.fail(w, r, err)
			return
		}
		personCode := personID
		if p, err := s.store.GetPerson(r.Context(), personID); err == nil {
			personCode = p.Code
		}
		projectCode := projectID
		if p, err := s.store.GetProject(r.Context(), projectID); err == nil {
			projectCode = p.Code
		}
		s.auditEvent(r, "ok", "assignment_create", assignmentID, personCode, projectCode)
		created++
	}
	if created == 1 {
		s.redirect(w, r, "/projects/"+projectID+"/assign", s.T(r, "flash.saved"))
		return
	}
	s.redirect(w, r, "/projects/"+projectID+"/assign", s.T(r, "assign.created_count", "count", created))
}

// handleAssignUpdate はパスのアサインをフォームの内容で更新します。
func (s *Server) handleAssignUpdate(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")
	assignment, ok := s.ownAssignment(w, r)
	if !ok {
		return
	}
	write, msg := s.readAssignmentValues(r, projectID, assignment.ID,
		formText(r, "person_id"), assignment.ProjectProcessID, formText(r, "role_id"),
		formText(r, "rate_kind"), r.FormValue("start_date"), r.FormValue("end_date"))
	if msg != "" {
		s.redirectWarn(w, r, "/projects/"+projectID+"/assign", msg)
		return
	}
	write.ProjectProcessID = assignment.ProjectProcessID
	if err := s.store.UpdateAssignment(r.Context(), assignment.ID, write); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.redirectWarn(w, r, "/projects/"+projectID+"/assign", s.T(r, "assign.duplicate_person_one"))
			return
		}
		s.fail(w, r, err)
		return
	}
	detail := assignment.PersonCode
	if write.PersonID != assignment.PersonID {
		detail = assignment.PersonCode + " -> " + write.PersonID
		if next, err := s.store.GetPerson(r.Context(), write.PersonID); err == nil {
			detail = assignment.PersonCode + " -> " + next.Code
		}
	}
	s.auditEvent(r, "ok", "assignment_update", assignment.ID, assignment.ProjectCode, detail)
	s.redirect(w, r, "/projects/"+projectID+"/assign", s.T(r, "flash.saved"))
}

// handleAssignDelete はパスのアサインと、その実績を削除します。
func (s *Server) handleAssignDelete(w http.ResponseWriter, r *http.Request) {
	assignment, ok := s.ownAssignment(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteAssignment(r.Context(), assignment.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "assignment_delete", assignment.ID, assignment.ProjectCode, assignment.PersonCode)
	s.redirect(w, r, "/projects/"+assignment.ProjectID+"/assign", s.T(r, "flash.deleted"))
}

// ownAssignment はパスのアサインが、同じパスの案件に属することを確認して返します。
func (s *Server) ownAssignment(w http.ResponseWriter, r *http.Request) (store.Assignment, bool) {
	assignment, err := s.store.GetAssignment(r.Context(), r.PathValue("aid"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && assignment.ProjectID != r.PathValue("id")) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return store.Assignment{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return store.Assignment{}, false
	}
	return assignment, true
}

// readAssignmentValues はアサイン1件分の入力を検証して返します。
// projectID は案件、assignmentID は更新対象です。新規なら assignmentID は空です。
// 開始日時点の単価が無いときはメッセージを返します。
func (s *Server) readAssignmentValues(r *http.Request, projectID, assignmentID, personID, processID, roleID, rateKind, startRaw, endRaw string) (store.AssignmentWrite, string) {
	write := store.AssignmentWrite{
		ProjectProcessID: processID,
		PersonID:         personID,
		RoleID:           roleID,
	}
	if assignmentID == "" {
		line, err := s.store.GetProcessLine(r.Context(), write.ProjectProcessID)
		if err != nil || line.ProjectID != projectID {
			return write, s.T(r, "projects.bad_process")
		}
	}
	start, msg := normalizeDate(s.locale(r), startRaw, true)
	if msg != "" {
		return write, msg
	}
	end, msg := normalizeDate(s.locale(r), endRaw, true)
	if msg != "" {
		return write, msg
	}
	if m := dateOrder(s.locale(r), start, end, s.T(r, "common.start_date"), s.T(r, "common.end_date")); m != "" {
		return write, m
	}
	person, err := s.store.GetPerson(r.Context(), write.PersonID)
	if err != nil {
		return write, s.T(r, "assign.bad_person")
	}
	if !person.Active {
		allowed := false
		if assignmentID != "" {
			current, err := s.store.GetAssignment(r.Context(), assignmentID)
			allowed = err == nil && current.PersonID == person.ID
		}
		if !allowed {
			return write, s.T(r, "assign.inactive_person")
		}
	}
	roles, err := s.store.ListRoles(r.Context())
	if err != nil {
		return write, s.T(r, "assign.role_load_failed")
	}
	var role store.Role
	found := false
	for _, item := range roles {
		if item.ID == write.RoleID {
			role = item
			found = true
		}
	}
	if !found {
		return write, s.T(r, "assign.bad_role")
	}
	if !role.Active && assignmentID != "" {
		current, err := s.store.GetAssignment(r.Context(), assignmentID)
		if err != nil || current.RoleID != role.ID {
			return write, s.T(r, "assign.inactive_role")
		}
	}
	if !role.Active && assignmentID == "" {
		return write, s.T(r, "assign.inactive_role")
	}
	rate, ok, err := s.store.FindRate(r.Context(), person.ID, role.ID, start)
	if err != nil {
		return write, s.T(r, "assign.rate_load_failed")
	}
	if !ok {
		return write, s.T(r, "assign.no_rate")
	}
	switch rateKind {
	case store.RateKindHourly, store.RateKindMonthly:
	default:
		return write, s.T(r, "assign.rate_kind_required")
	}
	if !store.RateKindOK(rateKind, rate, true) {
		if rateKind == store.RateKindMonthly {
			return write, s.T(r, "assign.no_monthly_rate")
		}
		return write, s.T(r, "assign.no_hourly_rate")
	}
	write.StartDate = start
	write.EndDate = end
	write.RateKind = rateKind
	return write, ""
}

// forecastPage は1案件の予実画面です。
// CostChart と EffortChart は工程ごと、TaskCharts はタスクごと（工程別に1つ）の横棒です。Trend は実績原価の累計の推移です。
type forecastPage struct {
	base
	Project     store.Project
	CanManage   bool
	Report      report.Report
	Trend       lineChart
	CostChart   barChart
	EffortChart barChart
	TaskCharts  []barChart
}

// taskGroup は1つの工程のタスクです。
type taskGroup struct {
	ProcessName string
	Tasks       []report.TaskRow
}

// groupTasks は tasks を工程ごとにまとめます。工程の並びは tasks に最初に出てきた順、工程の中は tasks の順です。
func groupTasks(tasks []report.TaskRow) []taskGroup {
	var groups []taskGroup
	index := map[string]int{}
	for _, task := range tasks {
		i, ok := index[task.ProcessName]
		if !ok {
			i = len(groups)
			index[task.ProcessName] = i
			groups = append(groups, taskGroup{ProcessName: task.ProcessName})
		}
		groups[i].Tasks = append(groups[i].Tasks, task)
	}
	return groups
}

// handleForecast はパスの案件の予実を計算して出します。
func (s *Server) handleForecast(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.store.LoadBundle(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	peers, err := s.store.ExpandMonthlyPeers(r.Context(), []store.Bundle{bundle})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now := time.Now()
	page := forecastPage{
		base:      s.page(w, r, "forecast.title"),
		Project:   bundle.Project,
		CanManage: true,
		Report:    report.BuildWithContext(bundle, peers, now),
	}
	page.CostChart, page.EffortChart = s.processCharts(r, page.Report)
	page.TaskCharts = s.taskCharts(r, page.Report)
	page.Trend = s.newLineChart(r, report.MonthlyActual(bundle, peers, now), orderYen(page.Report.OrderAmount))
	s.render(w, http.StatusOK, "forecast", page)
}

// activePersonOpts は people のうち有効な人だけを、プルダウンの選択肢にします。
func activePersonOpts(people []store.Person) []opt {
	var out []opt
	for _, p := range people {
		if p.Active {
			out = append(out, opt{ID: p.ID, Label: p.Code + " " + p.FullName()})
		}
	}
	return out
}

// activeRoleOpts は roles のうち有効な役割だけを選択肢にします。
func activeRoleOpts(roles []store.Role) []opt {
	var out []opt
	for _, role := range roles {
		if role.Active {
			out = append(out, opt{ID: role.ID, Label: role.Name})
		}
	}
	return out
}

// roleOpts は有効な役割に加え、current の役割が無効でも選択肢に残します。無効の印は loc の言語です。
func roleOpts(loc *i18n.Locale, roles []store.Role, current store.Assignment) []opt {
	out := activeRoleOpts(roles)
	for _, item := range out {
		if item.ID == current.RoleID {
			return out
		}
	}
	if current.RoleID != "" {
		out = append(out, opt{ID: current.RoleID, Label: loc.T("common.inactive_suffix", "label", current.RoleName)})
	}
	return out
}
