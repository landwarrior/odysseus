package web

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"odysseus/internal/config"
	"odysseus/internal/db"
	"odysseus/internal/store"

	"github.com/xuri/excelize/v2"
)

func TestTimeExcelExport(t *testing.T) {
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
	adminPassword, _, err := st.Seed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(st, config.Config{
		DataDir: dir, Driver: "sqlite", StandardMinutes: 480,
		SessionKey: bytes.Repeat([]byte("k"), 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	admin := newClient(t, ts.URL)

	body := admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {adminPassword}})
	body = admin.submit(t, "/password", url.Values{
		"csrf": {csrfOf(t, body)}, "current_password": {adminPassword},
		"new_password": {"adminpass1"}, "confirm_password": {"adminpass1"},
	})
	body = admin.submit(t, "/people", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"mgr1"}, "name": {"管理"}, "name_kana": {"次郎"},
		"password": {"managerpass"}, "active": {"1"}, "is_manager": {"1"},
	})
	body = admin.submit(t, "/people", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"m01"}, "name": {"山田"}, "name_kana": {"太郎"},
		"password": {"memberpass"}, "active": {"1"},
	})
	roles, err := st.ListRoles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pg string
	for _, role := range roles {
		if role.Name == "PG" {
			pg = role.ID
		}
	}
	mgrID := personID(t, st, "mgr1")
	memberID := personID(t, st, "m01")
	body = admin.submit(t, "/people/"+mgrID+"/rates", url.Values{
		"csrf": {csrfOf(t, body)}, "role_id": {pg}, "from_date": {"2026-04-01"}, "hourly_yen": {"5000"},
	})
	body = admin.submit(t, "/people/"+memberID+"/rates", url.Values{
		"csrf": {csrfOf(t, body)}, "role_id": {pg}, "from_date": {"2026-04-01"}, "hourly_yen": {"4000"},
	})
	processes, err := st.ListProcesses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var build string
	for _, process := range processes {
		if process.Name == "製造" {
			build = process.ID
		}
	}
	body = admin.submit(t, "/projects", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"P1"}, "name": {"案件一"}, "order_amount": {"800000"},
		"status": {"active"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
		"process_id": {build}, "line_start": {"2026-04-01"}, "line_end": {"2026-04-30"}, "line_days": {"5.0"},
		"manager_id": {mgrID},
	})
	project := projectByCode(t, st, "P1")
	lines, err := st.ListProcessLines(ctx, project.ID)
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	body = admin.submit(t, "/projects/"+project.ID+"/assignments", url.Values{
		"csrf": {csrfOf(t, body)}, "project_process_id": {lines[0].ID},
		"person_id": {memberID}, "role_" + lines[0].ID: {pg},
		"rate_kind": {"hourly"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
	})
	if err := st.ReplaceTasksByProcess(ctx, project.ID, map[string][]store.TaskWrite{
		build: {{Name: "画面", PlannedMinutes: 240}},
	}); err != nil {
		t.Fatal(err)
	}
	tasks, err := st.ListTasksByProject(ctx, project.ID)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("tasks: %+v %v", tasks, err)
	}
	assignments, err := st.ListAssignmentsByProject(ctx, project.ID)
	if err != nil || len(assignments) != 1 {
		t.Fatal(err)
	}
	timePage := admin.getBody(t, "/time?date=2026-04-03&person="+memberID)
	if strings.Contains(timePage, "当月の実績をExcel出力") {
		t.Fatalf("export should hide when month has no actuals:\n%s", timePage)
	}
	admin.submit(t, "/time", url.Values{
		"csrf": {csrfOf(t, timePage)}, "person_id": {memberID}, "work_date": {"2026-04-03"},
		"minutes_" + assignments[0].ID + "_" + tasks[0].ID: {"3"},
	})
	timePage = admin.getBody(t, "/time?date=2026-04-03&person="+memberID)
	if !strings.Contains(timePage, "当月の実績をExcel出力") {
		t.Fatalf("admin should see export after actuals:\n%s", timePage)
	}
	emptyMonth := admin.getBody(t, "/time?date=2026-05-01&person="+memberID)
	if strings.Contains(emptyMonth, "当月の実績をExcel出力") {
		t.Fatalf("export should hide on empty month:\n%s", emptyMonth)
	}

	status, headers, blob := admin.getBytes(t, "/time/export?date=2026-04-03&person="+memberID)
	if status != http.StatusOK {
		t.Fatalf("admin export: %d", status)
	}
	if !strings.Contains(headers.Get("Content-Type"), "spreadsheetml") {
		t.Fatalf("content-type = %q", headers.Get("Content-Type"))
	}
	disp := headers.Get("Content-Disposition")
	if !strings.Contains(disp, "actual_m01_2026-04.xlsx") || !strings.Contains(disp, "m01_2026-04.xlsx") {
		t.Fatalf("disposition = %q", disp)
	}
	f, err := excelize.OpenReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hours, err := f.GetCellValue("サマリ", "E4")
	if err != nil {
		t.Fatal(err)
	}
	if hours != "3" {
		t.Fatalf("summary hours = %q", hours)
	}

	member := newClient(t, ts.URL)
	body = member.submit(t, "/login", url.Values{"code": {"m01"}, "password": {"memberpass"}})
	body = member.submit(t, "/password", url.Values{
		"csrf": {csrfOf(t, body)}, "current_password": {"memberpass"},
		"new_password": {"memberpass2"}, "confirm_password": {"memberpass2"},
	})
	memberPage := member.getBody(t, "/time?date=2026-04-03")
	if !strings.Contains(memberPage, "当月の実績をExcel出力") {
		t.Fatalf("member should see export:\n%s", memberPage)
	}
	// 英語を選ぶと、Excel のシート名と見出し、ファイル名も英語になる。
	member.submit(t, "/language", url.Values{"csrf": {csrfOf(t, memberPage)}, "lang": {"en"}, "next": {"/time?date=2026-04-03"}})
	status, headers, blob = member.getBytes(t, "/time/export?date=2026-04-03")
	if status != http.StatusOK {
		t.Fatalf("member english export: %d", status)
	}
	if disp := headers.Get("Content-Disposition"); !strings.Contains(disp, "time_m01_2026-04.xlsx") {
		t.Fatalf("english disposition = %q", disp)
	}
	enBook, err := excelize.OpenReader(bytes.NewReader(blob))
	if err != nil {
		t.Fatal(err)
	}
	defer enBook.Close()
	if sheets := enBook.GetSheetList(); len(sheets) != 2 || sheets[0] != "Summary" || sheets[1] != "Detail" {
		t.Fatalf("english sheets = %v", sheets)
	}
	if head, _ := enBook.GetCellValue("Detail", "D3"); head != "Task" {
		t.Fatalf("english detail header = %q", head)
	}
	member.submit(t, "/language", url.Values{"csrf": {csrfOf(t, memberPage)}, "lang": {"ja"}, "next": {"/"}})
	status, _, _ = member.getBytes(t, "/time/export?date=2026-04-03")
	if status != http.StatusOK {
		t.Fatalf("member self export: %d", status)
	}
	status, _, bodyBytes := member.getBytes(t, "/time/export?date=2026-04-03&person="+mgrID)
	if status != http.StatusForbidden {
		t.Fatalf("member other export: %d %s", status, bodyBytes)
	}

	manager := newClient(t, ts.URL)
	body = manager.submit(t, "/login", url.Values{"code": {"mgr1"}, "password": {"managerpass"}})
	body = manager.submit(t, "/password", url.Values{
		"csrf": {csrfOf(t, body)}, "current_password": {"managerpass"},
		"new_password": {"managerpass2"}, "confirm_password": {"managerpass2"},
	})
	proxyPage := manager.getBody(t, "/time?date=2026-04-03&person="+memberID)
	if strings.Contains(proxyPage, "当月の実績をExcel出力") {
		t.Fatalf("manager proxy should hide export:\n%s", proxyPage)
	}
	status, _, bodyBytes = manager.getBytes(t, "/time/export?date=2026-04-03&person="+memberID)
	if status != http.StatusForbidden {
		t.Fatalf("manager proxy export: %d %s", status, bodyBytes)
	}

	slashStatus, slashBody := member.get(t, "/time?date=2026/04/03")
	if slashStatus != http.StatusOK {
		t.Fatalf("slash date page: %d %s", slashStatus, slashBody)
	}
	if !strings.Contains(slashBody, `value="2026-04-03"`) {
		t.Fatalf("slash date should normalize:\n%s", slashBody)
	}

	order := int64(800000)
	if _, err := st.SaveProject(ctx, store.Project{
		ID: project.ID, Code: "P1", Name: "案件一", OrderAmount: &order,
		StartDate: "2026-04-01", EndDate: "2026-04-30", Status: "closed",
	}, []store.LineWrite{{
		ProcessID: build, StartDate: "2026-04-01", EndDate: "2026-04-30", PlannedMinutes: 5 * 480,
	}}); err != nil {
		t.Fatal(err)
	}
	closedPage := member.getBody(t, "/time?date=2026-04-10")
	if !strings.Contains(closedPage, "当月の実績をExcel出力") {
		t.Fatalf("closed-only month should still allow self export:\n%s", closedPage)
	}
	status, _, _ = member.getBytes(t, "/time/export?date=2026-04-10")
	if status != http.StatusOK {
		t.Fatalf("closed-only export: %d", status)
	}
}

func (c *client) getBytes(t *testing.T, path string) (int, http.Header, []byte) {
	t.Helper()
	res, err := c.http.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Clone(), body
}
