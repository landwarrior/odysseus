package web

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"odysseus/internal/store"
)

// japaneseText は、訳し漏れの目印にする文字（ひらがなと、和文の句読点・かっこ）です。
// 初期データの工程名や管理者名は漢字とカタカナだけなので、これに掛かりません。
var japaneseText = regexp.MustCompile(`[\x{3040}-\x{309F}\x{3001}\x{3002}\x{300C}\x{300D}\x{FF08}\x{FF09}]+`)

// 英語を選ぶと、どの画面にもひらがなや和文の句読点が残らない（登録データを除く）。
func TestEnglishPagesHaveNoJapaneseText(t *testing.T) {
	ctx := context.Background()
	ts, st := newSessionTestServer(t)
	admin := newClient(t, ts.URL)
	admin.submit(t, "/language", url.Values{"lang": {"en"}, "next": {"/login"}})
	body := admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	checkEnglish(t, "/ (empty)", body)

	body = admin.submit(t, "/people", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"m01"}, "name": {"Smith"}, "name_kana": {"Ann"},
		"password": {"memberpass"}, "active": {"1"}, "is_manager": {"1"},
	})
	checkEnglish(t, "person created", body)
	var pg, build string
	roles, err := st.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		if role.Name == "PG" {
			pg = role.ID
		}
	}
	processes, err := st.ListProcesses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, process := range processes {
		if err := st.UpdateProcess(ctx, store.Process{ID: process.ID, Name: "Phase " + process.Color + process.ID[len(process.ID)-4:], SortOrder: process.SortOrder, Active: process.Active, Color: process.Color}); err != nil {
			t.Fatal(err)
		}
		build = process.ID
	}
	memberID := personID(t, st, "m01")
	body = admin.submit(t, "/people/"+memberID+"/rates", url.Values{
		"csrf": {csrfOf(t, body)}, "role_id": {pg}, "from_date": {"2026-04-01"},
		"hourly_yen": {"5000"}, "monthly_yen": {"400000"},
	})
	checkEnglish(t, "rate created", body)
	body = admin.submit(t, "/projects", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"P1"}, "name": {"Project One"}, "order_amount": {"1000000"},
		"status": {"active"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
		"process_id": {build}, "line_start": {"2026-04-01"}, "line_end": {"2026-04-30"},
		"task_process_id": {build}, "task_id": {""}, "task_name": {"Screens"}, "task_remarks": {""}, "task_days": {"2.0"},
	})
	checkEnglish(t, "project created", body)
	project := projectByCode(t, st, "P1")
	lines, err := st.ListProcessLines(ctx, project.ID)
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	body = admin.submit(t, "/projects/"+project.ID+"/assignments", url.Values{
		"csrf": {csrfOf(t, body)}, "project_process_id": {lines[0].ID},
		"person_id": {memberID}, "role_" + lines[0].ID: {pg},
		"rate_kind": {"monthly"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
	})
	checkEnglish(t, "assignment created", body)
	if err := st.UpsertHoliday(ctx, "2026-04-29", "Holiday"); err != nil {
		t.Fatal(err)
	}

	pages := []string{
		"/", "/password", "/people", "/people/new", "/people/" + memberID, "/roles", "/processes", "/holidays",
		"/projects", "/projects?status=active&from=2026-03&to=2026-06", "/projects/new",
		"/projects/" + project.ID, "/projects/" + project.ID + "/schedule?from=2026-03&to=2026-05",
		"/projects/" + project.ID + "/assign", "/projects/" + project.ID + "/forecast",
		"/time?date=2026-04-01&person=" + memberID,
	}
	for _, path := range pages {
		checkEnglish(t, path, admin.getBody(t, path))
	}
	timePage := admin.getBody(t, "/time?date=2026-04-01&person="+memberID)
	assignments, err := st.ListAssignmentsByProject(ctx, project.ID)
	if err != nil || len(assignments) != 1 {
		t.Fatal(err)
	}
	tasks, err := st.ListTasksByProject(ctx, project.ID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %v %v", tasks, err)
	}
	body = admin.submit(t, "/time", url.Values{
		"csrf": {csrfOf(t, timePage)}, "person_id": {memberID}, "work_date": {"2026-04-01"},
		"minutes_" + assignments[0].ID + "_" + tasks[0].ID: {"3"},
	})
	checkEnglish(t, "time saved", body)
	if !strings.Contains(body, "Export this month to Excel") {
		t.Fatalf("export link missing:\n%s", body)
	}
	// 入力の誤りも英語で出る。
	status, warn := admin.postStatus(t, "/time", url.Values{
		"csrf": {csrfOf(t, body)}, "person_id": {memberID}, "work_date": {"2026-04-01"},
		"minutes_" + assignments[0].ID + "_" + tasks[0].ID: {"25"},
	})
	if status != 400 || !strings.Contains(warn, "cannot exceed 24 hours") {
		t.Fatalf("day limit warning: %d\n%s", status, warn)
	}
	checkEnglish(t, "time warning", warn)
	// 入力エラーで出し直した画面で言語を切り替えたら、ホームではなく同じ画面へ戻る。
	if got, want := nextOf(t, warn), "/time?date=2026-04-01&person="+memberID; got != want {
		t.Errorf("time warning next = %q, want %q", got, want)
	}
	_, warn = admin.postStatus(t, "/people", url.Values{"csrf": {csrfOf(t, body)}, "code": {"m01"}, "name": {"Dup"}, "password": {"memberpass"}})
	if got := nextOf(t, warn); got != "/people/new" {
		t.Errorf("person create warning next = %q", got)
	}
	_, warn = admin.postStatus(t, "/people/"+memberID, url.Values{"csrf": {csrfOf(t, body)}, "code": {""}, "name": {"Smith"}})
	if got := nextOf(t, warn); got != "/people/"+memberID {
		t.Errorf("person update warning next = %q", got)
	}
	_, warn = admin.get(t, "/projects?from=2026-05&to=2026-01")
	if !strings.Contains(warn, "The first month is after the last month.") {
		t.Fatalf("range warning missing:\n%s", warn)
	}
}

func checkEnglish(t *testing.T, label, body string) {
	t.Helper()
	if m := japaneseText.FindAllString(body, 5); len(m) > 0 {
		t.Errorf("%s: Japanese text remains: %q", label, m)
	}
}

var nextField = regexp.MustCompile(`name="next" value="([^"]*)"`)

// nextOf は body の言語選択フォームにある戻り先（next）を返します。
func nextOf(t *testing.T, body string) string {
	t.Helper()
	m := nextField.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("next field missing:\n%s", body)
	}
	return html.UnescapeString(m[1])
}

// postStatus は path へ form を送り、状態と本文を返します。400 台でも止めません。
func (c *client) postStatus(t *testing.T, path string, form url.Values) (int, string) {
	t.Helper()
	res, err := c.http.PostForm(c.base+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, readAll(t, res)
}
