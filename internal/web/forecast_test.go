package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"odysseus/internal/store"
)

// TestForecastBudgetCells は、予実画面の工程カードで、予算が未入力なら「—」、0 円や金額の入力があればその額を出すことを確かめます。
func TestForecastBudgetCells(t *testing.T) {
	ctx := context.Background()
	ts, st := newSessionTestServer(t)
	processes, err := st.ListProcesses(ctx)
	if err != nil || len(processes) < 3 {
		t.Fatalf("processes: %d %v", len(processes), err)
	}
	id, err := st.SaveProject(ctx, store.Project{Code: "P1", Name: "予算案件", Status: "active"}, []store.LineWrite{
		{ProcessID: processes[0].ID, PlannedMinutes: 480},
		{ProcessID: processes[1].ID, PlannedMinutes: 480, BudgetYen: store.Yen(0)},
		{ProcessID: processes[2].ID, PlannedMinutes: 480, BudgetYen: store.Yen(12345)},
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := newClient(t, ts.URL)
	admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})
	body := admin.getBody(t, "/projects/"+id+"/forecast")
	for _, want := range []string{"—", "¥0", "¥12,345"} {
		if cell := "<dt>予算</dt><dd>" + want + "</dd>"; strings.Count(body, cell) != 1 {
			t.Errorf("want one %q\n%s", cell, body)
		}
	}
}
