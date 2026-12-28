package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"odysseus/internal/store"
)

// consistencyApp は管理者でログインした画面と、単価のある人材 m1（山田 太郎）を用意したものです。
type consistencyApp struct {
	url       string
	st        *store.Store
	admin     *client
	adminID   string
	memberID  string
	roleID    string
	processID string
}

func newConsistencyApp(t *testing.T) consistencyApp {
	t.Helper()
	ctx := context.Background()
	ts, st := newSessionTestServer(t)
	member, err := st.InsertPerson(ctx, store.NewPerson{Code: "m1", Name: "山田", NameKana: "太郎", Password: "memberpass", Active: true})
	if err != nil {
		t.Fatal(err)
	}
	roles, err := st.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	processes, err := st.ListProcesses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	app := consistencyApp{url: ts.URL, st: st, admin: newClient(t, ts.URL), adminID: personID(t, st, "admin"),
		memberID: member.ID, roleID: roles[0].ID, processID: processes[0].ID}
	app.admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	return app
}

// project は予定 480 分の工程を1つ持つ案件を作り、person を 2026-04 の間アサインします。
func (a consistencyApp) project(t *testing.T, code, person string) (projectID, assignmentID string) {
	t.Helper()
	ctx := context.Background()
	projectID, err := a.st.SaveProject(ctx, store.Project{Code: code, Name: "案件" + code, Status: "active"},
		[]store.LineWrite{{ProcessID: a.processID, PlannedMinutes: 480}})
	if err != nil {
		t.Fatal(err)
	}
	lines, err := a.st.ListProcessLines(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	assignmentID, err = a.st.CreateAssignment(ctx, store.AssignmentWrite{ProjectProcessID: lines[0].ID, PersonID: person,
		RoleID: a.roleID, StartDate: "2026-04-01", EndDate: "2026-04-30", RateKind: store.RateKindHourly})
	if err != nil {
		t.Fatal(err)
	}
	return projectID, assignmentID
}

func (a consistencyApp) closeProject(t *testing.T, projectID string) {
	t.Helper()
	ctx := context.Background()
	p, err := a.st.GetProject(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	p.Status = "closed"
	if _, err := a.st.SaveProject(ctx, p, []store.LineWrite{{ProcessID: a.processID, PlannedMinutes: 480}}); err != nil {
		t.Fatal(err)
	}
}

func (a consistencyApp) save(t *testing.T, assignmentID string, minutes int64) {
	t.Helper()
	if err := a.st.SaveDay(context.Background(), []store.DayCell{{AssignmentID: assignmentID, WorkDate: "2026-04-10", Minutes: minutes}}); err != nil {
		t.Fatal(err)
	}
}

func (a consistencyApp) minutes(t *testing.T, assignmentID string) int64 {
	t.Helper()
	entries, err := a.st.ListEntries(context.Background(), []string{assignmentID}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, e := range entries {
		sum += e.Minutes
	}
	return sum
}

// post は 400 も受け取れるように、状態と本文を返します。
func (a consistencyApp) post(t *testing.T, path string, form url.Values) (int, string) {
	t.Helper()
	res, err := a.admin.http.PostForm(a.url+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func (a consistencyApp) timeForm(t *testing.T) url.Values {
	t.Helper()
	body := a.admin.getBody(t, "/time?date=2026-04-10&person="+a.memberID)
	return url.Values{"csrf": {csrfOf(t, body)}, "person_id": {a.memberID}, "work_date": {"2026-04-10"}}
}

// TestTimeSaveDoesNotSwitchPerson は、開いている間に対象者が候補から外れても、別の人の実績を書き換えないことを確かめます。
func TestTimeSaveDoesNotSwitchPerson(t *testing.T) {
	a := newConsistencyApp(t)
	_, mine := a.project(t, "A", a.adminID)
	closing, theirs := a.project(t, "B", a.memberID)
	a.save(t, mine, 480)
	form := a.timeForm(t)
	a.closeProject(t, closing)
	form.Set("minutes_"+theirs, "3")
	_, body := a.post(t, "/time", form)
	if got := a.minutes(t, mine); got != 480 {
		t.Fatalf("別の人の実績が変わった: %d 分", got)
	}
	if !strings.Contains(body, "登録しませんでした") || strings.Contains(body, "登録しました") {
		t.Fatalf("登録しなかったことを伝えていない:\n%s", body)
	}
}

// TestTimeSaveKeepsFieldsNotInForm は、フォームに無かった欄の実績を消さないことを確かめます。
func TestTimeSaveKeepsFieldsNotInForm(t *testing.T) {
	a := newConsistencyApp(t)
	_, first := a.project(t, "A", a.memberID)
	form := a.timeForm(t)
	_, added := a.project(t, "B", a.memberID)
	a.save(t, added, 240)
	form.Set("minutes_"+first, "3")
	if status, body := a.post(t, "/time", form); status != http.StatusOK {
		t.Fatalf("status %d\n%s", status, body)
	}
	if a.minutes(t, first) != 180 || a.minutes(t, added) != 240 {
		t.Fatalf("first=%d added=%d", a.minutes(t, first), a.minutes(t, added))
	}
	// 送った欄の空欄は、これまでどおり削除。
	form.Set("minutes_"+first, "")
	a.post(t, "/time", form)
	if got := a.minutes(t, first); got != 0 {
		t.Fatalf("空欄で消えない: %d", got)
	}
}

// TestTimeSaveReportsVanishedField は、無くなった欄に入れた値を黙って捨てないことを確かめます。
func TestTimeSaveReportsVanishedField(t *testing.T) {
	a := newConsistencyApp(t)
	_, open := a.project(t, "A", a.memberID)
	closing, gone := a.project(t, "B", a.memberID)
	form := a.timeForm(t)
	a.closeProject(t, closing)
	form.Set("minutes_"+open, "2.5")
	form.Set("minutes_"+gone, "3")
	status, body := a.post(t, "/time", form)
	if status != http.StatusBadRequest || !strings.Contains(body, "入力できる欄が変わりました") || !strings.Contains(body, `value="2.5"`) {
		t.Fatalf("status %d\n%s", status, body)
	}
	if a.minutes(t, open) != 0 {
		t.Fatal("確かめてもらう前に保存した")
	}
}

// TestTimeDayLimitCountsClosedProjects は、完了した案件の実績も 24 時間に数え、エラーでも入力値と氏名を出すことを確かめます。
func TestTimeDayLimitCountsClosedProjects(t *testing.T) {
	a := newConsistencyApp(t)
	_, open := a.project(t, "A", a.memberID)
	closing, closed := a.project(t, "B", a.memberID)
	a.save(t, closed, 16*60)
	a.closeProject(t, closing)
	form := a.timeForm(t)
	form.Set("minutes_"+open, "9")
	status, body := a.post(t, "/time", form)
	if status != http.StatusBadRequest {
		t.Fatalf("status %d", status)
	}
	for _, want := range []string{`value="9"`, `data-time-base="16"`, "m1 山田 太郎"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// TestHomeEffortUsesDisplayedDays は、同じ人日に見える工数をホームでも超過にしないことを確かめます。
func TestHomeEffortUsesDisplayedDays(t *testing.T) {
	a := newConsistencyApp(t)
	_, id := a.project(t, "A", a.memberID)
	a.save(t, id, 486)
	if strings.Contains(a.admin.getBody(t, "/"), "（超過）") {
		t.Error("1.0 人日どうしで超過になった")
	}
	a.save(t, id, 528)
	if !strings.Contains(a.admin.getBody(t, "/"), "110%（超過）") {
		t.Error("1.1 人日で超過にならない")
	}
}

// TestUnsetRateStaysInSchedule は、単価が未設定のアサインを 0 円（OJT）と混同しないことを確かめます。
func TestUnsetRateStaysInSchedule(t *testing.T) {
	ctx := context.Background()
	a := newConsistencyApp(t)
	projectID, id := a.project(t, "A", a.memberID)
	srv := &Server{store: a.st}
	check := func(want bool) {
		t.Helper()
		assigns, err := a.st.ListAssignmentsByProject(ctx, projectID)
		if err != nil {
			t.Fatal(err)
		}
		got, err := srv.assignmentBillable(ctx, assigns)
		if err != nil || got[id] != want {
			t.Fatalf("billable=%v want %v err=%v", got[id], want, err)
		}
	}
	check(true)
	if _, err := a.st.InsertRate(ctx, store.Rate{PersonID: a.memberID, RoleID: a.roleID, FromDate: "2026-01-01", HourlyYen: store.Yen(0)}); err != nil {
		t.Fatal(err)
	}
	check(false)
}

// TestProjectCreateErrors は、名前の無いタスクを黙って捨てず、言語の切替後に作成画面へ戻ることを確かめます。
func TestProjectCreateErrors(t *testing.T) {
	a := newConsistencyApp(t)
	status, body := a.post(t, "/projects", url.Values{
		"csrf": {csrfOf(t, a.admin.getBody(t, "/projects/new"))}, "code": {"P"}, "name": {"案件"}, "status": {"active"},
		"process_id": {a.processID}, "line_start": {""}, "line_end": {""}, "line_budget": {""},
		"task_process_id": {a.processID}, "task_id": {""}, "task_name": {""}, "task_remarks": {""}, "task_days": {"2.0"},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("status %d", status)
	}
	for _, want := range []string{"タスク名を入力してください", `value="2.0"`, `name="next" value="/projects/new"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// TestScheduleReadOnlyCellsHavePeriod は、担当外の案件のセルにも、JS が割当合計を数えるための年月と旬があることを確かめます。
func TestScheduleReadOnlyCellsHavePeriod(t *testing.T) {
	ctx := context.Background()
	a := newConsistencyApp(t)
	manager, err := a.st.InsertPerson(ctx, store.NewPerson{Code: "g1", Name: "責任", Password: "managerpass", Active: true, IsManager: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.UpdatePassword(ctx, manager.ID, "managerpass"); err != nil {
		t.Fatal(err)
	}
	own, _ := a.project(t, "A", a.memberID)
	other, _ := a.project(t, "B", a.memberID)
	if err := a.st.ReplaceProjectManagers(ctx, own, []string{manager.ID}); err != nil {
		t.Fatal(err)
	}
	for id, minutes := range map[string]int64{own: 480, other: 960} {
		lines, err := a.st.ListProcessLines(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.st.UpsertProcessAllocation(ctx, lines[0].ID, "2026-04", 1, minutes); err != nil {
			t.Fatal(err)
		}
	}
	c := newClient(t, a.url)
	c.submit(t, "/login", url.Values{"code": {"g1"}, "password": {"managerpass"}})
	body := c.getBody(t, "/projects?from=2026-04&to=2026-04")
	if !strings.Contains(body, `<div class="effort-field" data-ym="2026-04" data-decade="1"`) {
		t.Fatalf("missing period on read-only cell:\n%s", body)
	}
}
