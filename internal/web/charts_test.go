package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"odysseus/internal/report"
	"odysseus/internal/store"
)

// TestNewMeter は、横棒の割合・超過・上限なしの扱いを確かめます。
func TestNewMeter(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	m := srv.newMeter(r, "原価", 600, 1000)
	if m.Over || m.FillPct != 60 || m.LimitPct != 100 || m.Value != "60%" {
		t.Errorf("within: %+v", m)
	}
	m = srv.newMeter(r, "原価", 1250, 1000)
	if !m.Over || m.FillPct != 100 || m.LimitPct != 80 || m.Value != "125%（超過）" {
		t.Errorf("over: %+v", m)
	}
	m = srv.newMeter(r, "原価", 500, 0)
	if m.HasLimit || m.Value != "—" {
		t.Errorf("no limit: %+v", m)
	}
}

// TestNiceCeil は、目盛りの上端が値以上のきりのよい数になることを確かめます。
func TestNiceCeil(t *testing.T) {
	for in, want := range map[int64]int64{0: 1, 1: 1, 3: 4, 9: 10, 2100: 2500, 3200000: 4000000, 9000000: 10000000, 4800: 5000} {
		if got := niceCeil(in); got != want {
			t.Errorf("niceCeil(%d) = %d, want %d", in, got, want)
		}
	}
}

// TestMonthLabels は、月の目盛りが上限ほどに間引かれ、最後の月が必ず入ることを確かめます。
func TestMonthLabels(t *testing.T) {
	var points []linePoint
	for i, m := range []string{"04", "05", "06", "07", "08", "09", "10", "11"} {
		points = append(points, linePoint{XPct: 3 + 94*float64(i)/7, Month: "2026-" + m})
	}
	got := monthLabels(points, 3)
	var months []string
	for _, l := range got {
		months = append(months, l.Label)
	}
	if len(months) != 3 || months[0] != "2026-04" || months[2] != "2026-11" {
		t.Fatalf("labels = %v", months)
	}
	if got[0].Anchor != "start" || got[2].Anchor != "end" {
		t.Fatalf("anchors = %+v", got)
	}
	if one := monthLabels(points[:1], 3); len(one) != 1 || one[0].Anchor != "middle" {
		t.Fatalf("single = %+v", one)
	}
}

// TestGroupTasks は、タスクが工程ごとにまとまり、工程は最初に出た順、工程の中は元の順になることを確かめます。
func TestGroupTasks(t *testing.T) {
	got := groupTasks([]report.TaskRow{
		{ProcessName: "設計", Name: "画面"},
		{ProcessName: "製造", Name: "受注"},
		{ProcessName: "設計", Name: "API"},
	})
	if len(got) != 2 || got[0].ProcessName != "設計" || got[1].ProcessName != "製造" {
		t.Fatalf("groups = %+v", got)
	}
	if len(got[0].Tasks) != 2 || got[0].Tasks[0].Name != "画面" || got[0].Tasks[1].Name != "API" {
		t.Fatalf("design tasks = %+v", got[0].Tasks)
	}
	if groupTasks(nil) != nil {
		t.Fatal("no tasks should give no groups")
	}
}

// TestHomeMetersCompareCostWithPlan は、原価の横棒が予算ではなく予定原価と比べることを確かめます。
// 予算（工程予算の合計）は準委任を含まず、実績原価は含むため、予算と比べると準委任のある案件で過大になります。
func TestHomeMetersCompareCostWithPlan(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	rep := report.Report{BudgetYen: 500, PlannedCostYen: 2000, ActualCostYen: 1000, PlannedMinutes: 480, ActualMinutes: 240}
	cost := srv.homeMeters(r, rep)[0]
	if cost.Over || cost.Value != "50%" || cost.Label != "原価（予定比）" {
		t.Fatalf("cost meter = %+v", cost)
	}
}

// TestHomeRowOverFollowsCostMeter は、赤いカードの判定が原価の横棒の超過と同じになることを確かめます。
// 工程の予算超過があっても案件全体で予定原価に収まれば赤くせず、準委任で予定原価を超えれば工程に超過がなくても赤くします。
func TestHomeRowOverFollowsCostMeter(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	cases := []struct {
		name string
		rep  report.Report
		want bool
	}{
		{"process over, total within plan", report.Report{
			PlannedCostYen: 2000, ActualCostYen: 1500,
			Processes: []report.ProcessRow{{Name: "設計", BudgetYen: 500, ActualCostYen: 800, ActualMinutes: 60, OverBudget: true}},
		}, false},
		{"no process over, total over plan", report.Report{
			PlannedCostYen: 2000, ActualCostYen: 2500,
			Processes: []report.ProcessRow{{Name: "設計", BudgetYen: 1000, ActualCostYen: 500, ActualMinutes: 60}},
		}, true},
		{"no plan", report.Report{ActualCostYen: 100}, false},
	}
	for _, c := range cases {
		row := srv.newHomeRow(r, store.Project{}, c.rep)
		if row.OverPlan != c.want || row.OverPlan != row.Meters[0].Over {
			t.Errorf("%s: OverPlan = %v, meter over = %v, want %v", c.name, row.OverPlan, row.Meters[0].Over, c.want)
		}
	}
}

// TestChartTicksStayConsistent は、目盛りの文字と位置が合い、同じ値の目盛りが重ならないことを確かめます。
func TestChartTicksStayConsistent(t *testing.T) {
	c := newBarChart("t", []barSeries{{Label: "a", Class: "series-1"}}, []string{"x"}, []string{""}, [][]int64{{21}},
		func(n int64) string { return strconv.FormatInt(n, 10) })
	if mid := c.Ticks[1]; mid.Label != "12" || mid.Pct != 48 {
		t.Fatalf("middle tick of scale 25 = %+v", mid)
	}

	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	line := srv.newLineChart(r, []report.MonthPoint{{Month: "2026-04", ActualKnown: true}}, 0)
	seen := map[string]bool{}
	for _, tick := range line.YTicks {
		if seen[tick.Label] {
			t.Fatalf("duplicate y tick %q in %+v", tick.Label, line.YTicks)
		}
		seen[tick.Label] = true
	}
}
