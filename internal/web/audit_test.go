package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"odysseus/internal/audit"
)

func TestAuditLoginAndPasswordAreRecordedWithoutSecrets(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	logger, err := audit.Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logger.Close() })
	srv.SetAudit(logger)

	h := srv.Handler()
	if status := postFormHandler(t, h, "/login", url.Values{"code": {"admin"}, "password": {"wrong-password"}}); status != http.StatusBadRequest {
		t.Fatalf("failed login status %d", status)
	}
	if status := postFormHandler(t, h, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}}); status != http.StatusSeeOther {
		t.Fatalf("login status %d", status)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if strings.Contains(text, "wrong-password") || strings.Contains(text, "adminpass1") {
		t.Fatalf("秘密がログに残っている:\n%s", text)
	}
	var sawFail, sawOK bool
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		var ev audit.Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("JSON ではない: %s", line)
		}
		if ev.Action == "login" && ev.Result == "fail" && ev.Actor == "admin" {
			sawFail = true
		}
		if ev.Action == "login" && ev.Result == "ok" && ev.Actor == "admin" {
			sawOK = true
		}
	}
	if !sawFail || !sawOK {
		t.Fatalf("ログインの成否が残っていない:\n%s", text)
	}
}

func TestAuditUnknownLoginCodeIsRedacted(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	logger, err := audit.Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetAudit(logger)
	secret := "ThisLooksLikeAPassword99"
	if status := postFormHandler(t, srv.Handler(), "/login", url.Values{"code": {secret}, "password": {"x"}}); status != http.StatusBadRequest {
		t.Fatalf("status %d", status)
	}
	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), secret) {
		t.Fatalf("存在しないコードが残っている:\n%s", body)
	}
	if !strings.Contains(string(body), `"actor":"-"`) {
		t.Fatalf("伏せ字が無い:\n%s", body)
	}
}

func TestAuditRecordsMutationsAndAllocation(t *testing.T) {
	srv, st := newSessionTestApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "audit.log")
	logger, err := audit.Open(dir, path)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetAudit(logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	admin := newClient(t, ts.URL)

	body := admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	body = admin.submit(t, "/people", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"m01"}, "name": {"山田"},
		"password": {"memberpass"}, "active": {"1"}, "is_manager": {"1"},
	})
	body = admin.submit(t, "/roles", url.Values{
		"csrf": {csrfOf(t, body)}, "name": {"監査役割"}, "active": {"1"},
	})
	roles, err := st.ListRoles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var roleID string
	for _, role := range roles {
		if role.Name == "監査役割" {
			roleID = role.ID
		}
	}
	if roleID == "" {
		t.Fatal("役割が作られていない")
	}
	body = admin.submit(t, "/roles/"+roleID+"/delete", url.Values{"csrf": {csrfOf(t, body)}})

	processes, err := st.ListProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	body = admin.submit(t, "/projects", url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"P1"}, "name": {"監査案件"},
		"status": {"active"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
		"process_id": {processes[0].ID}, "line_start": {"2026-04-01"}, "line_end": {"2026-04-30"}, "line_days": {"1.0"},
	})
	project := projectByCode(t, st, "P1")
	mgrID := personID(t, st, "m01")
	body = admin.submit(t, "/projects/"+project.ID, url.Values{
		"csrf": {csrfOf(t, body)}, "code": {"P1"}, "name": {"監査案件"},
		"status": {"active"}, "start_date": {"2026-04-01"}, "end_date": {"2026-04-30"},
		"process_id": {processes[0].ID}, "line_start": {"2026-04-01"}, "line_end": {"2026-04-30"}, "line_days": {"1.0"},
		"manager_id": {mgrID},
	})
	lines, err := st.ListProcessLines(context.Background(), project.ID)
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines: %+v %v", lines, err)
	}
	projectsPage := admin.getBody(t, "/projects")
	admin.submit(t, "/projects/allocations", url.Values{
		"csrf": {csrfOf(t, projectsPage)}, "project_process_id": {lines[0].ID},
		"year_month": {"2026-04"}, "decade": {"1"}, "effort": {"1.0"},
	})

	if err := logger.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	events := readAuditEvents(t, raw)
	if !hasAudit(events, "person_create", "m01") {
		t.Fatalf("person_create が無い:\n%s", raw)
	}
	if !hasAuditDetail(events, "person_create", "manager") {
		t.Fatalf("責任者フラグが残っていない:\n%s", raw)
	}
	if !hasAudit(events, "role_delete", "監査役割") {
		t.Fatalf("削除した役割名が残っていない:\n%s", raw)
	}
	if !hasAudit(events, "allocation_save", "P1") {
		t.Fatalf("allocation_save の案件コードが無い:\n%s", raw)
	}
	if !hasAuditDetail(events, "project_update", "manager_add=m01") {
		t.Fatalf("責任者の追加が残っていない:\n%s", raw)
	}
	for _, ev := range events {
		if ev.Action == "role_delete" && ev.TargetID != roleID {
			t.Fatalf("role_delete の ID が違う: %+v", ev)
		}
		if ev.Action == "person_create" && ev.TargetID == "" {
			t.Fatalf("person_create に ID が無い: %+v", ev)
		}
	}
}

func postFormHandler(t *testing.T, h http.Handler, path string, form url.Values) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func readAuditEvents(t *testing.T, raw []byte) []audit.Event {
	t.Helper()
	var out []audit.Event
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var ev audit.Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("JSON ではない: %s", line)
		}
		out = append(out, ev)
	}
	return out
}

func hasAudit(events []audit.Event, action, target string) bool {
	for _, ev := range events {
		if ev.Action == action && ev.Target == target && ev.Result == "ok" {
			return true
		}
	}
	return false
}

func hasAuditDetail(events []audit.Event, action, detailPart string) bool {
	for _, ev := range events {
		if ev.Action == action && strings.Contains(ev.Detail, detailPart) {
			return true
		}
	}
	return false
}

func hasAuditAction(events []audit.Event, action string) bool {
	for _, ev := range events {
		if ev.Action == action && ev.Result == "ok" {
			return true
		}
	}
	return false
}
