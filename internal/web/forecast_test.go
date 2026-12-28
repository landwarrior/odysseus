package web

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"odysseus/internal/report"
	"odysseus/internal/store"
)

// TestForecastBudgetCells は、予実画面の工程別の原価のツールチップで、予算が未入力なら「—」、0 円や金額の入力があればその額を出すことを確かめます。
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
	for i, want := range []string{"—", "¥0", "¥12,345"} {
		if cell := `data-tip-value="` + want + `" data-tip-label="` + processes[i].Name + ` · 予算"`; strings.Count(body, cell) != 1 {
			t.Errorf("want one %q\n%s", cell, body)
		}
	}
}

// TestForecastNamesPeopleWithoutRate は、単価が未設定の人の名前が、請負と準委任それぞれの警告に出ることを確かめます。
func TestForecastNamesPeopleWithoutRate(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	var out strings.Builder
	page := forecastPage{Report: report.Report{UnsetMinutes: 720,
		UnsetHourlyPeople: []string{"山田 太郎", "佐藤 花子"}, UnsetMonthlyPeople: []string{"鈴木 一郎"}}}
	if err := srv.tmpls["ja"].ExecuteTemplate(&out, "forecast", page); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"12 時間あります（山田 太郎、佐藤 花子）", "未設定の人がいます（鈴木 一郎）"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
