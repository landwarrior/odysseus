package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"odysseus/internal/report"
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

// TestHomeMetersCompareCostWithOrder は、原価の横棒が予算ではなく受注金額と比べることを確かめます。
// 予算は準委任を含まないため、請負と準委任を含む実績原価とは範囲が合いません。
func TestHomeMetersCompareCostWithOrder(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	order := int64(4000)
	rep := report.Report{OrderAmount: &order, ActualCostYen: 1000, PlannedMinutes: 480, ActualMinutes: 240}
	cost := srv.homeMeters(r, rep)[0]
	if cost.Over || cost.Value != "25%" || cost.Label != "原価（受注比）" {
		t.Fatalf("cost meter = %+v", cost)
	}
	rep.OrderAmount = nil
	if cost := srv.homeMeters(r, rep)[0]; cost.HasLimit || cost.Value != "—" {
		t.Fatalf("cost meter without order = %+v", cost)
	}
}

// TestLineChartOrderLine は、推移グラフの横線が受注金額の位置に出て、未設定なら出ないことを確かめます。
func TestLineChartOrderLine(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	points := []report.MonthPoint{{Month: "2026-04", ActualCostYen: 300000, ActualKnown: true}}
	line := srv.newLineChart(r, points, 1000000)
	if !line.HasOrder || line.OrderLabel != "受注金額 ¥1,000,000" {
		t.Fatalf("order line = %+v", line)
	}
	if top := line.YTicks[len(line.YTicks)-1]; line.OrderY != top.Y {
		t.Fatalf("order line y %v, top tick %+v", line.OrderY, top)
	}
	if line := srv.newLineChart(r, points, 0); line.HasOrder {
		t.Fatalf("order line without order = %+v", line)
	}
}

// TestProcessChartsWithoutBudget は、予算が未入力の工程の棒が 0 円ではなく「—」になり、値の並びが工程ごとに保たれることを確かめます。
func TestProcessChartsWithoutBudget(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	budget := int64(10000)
	cost, _ := srv.processCharts(r, report.Report{Processes: []report.ProcessRow{
		{Name: "設計", ActualCostYen: 5000},
		{Name: "製造", BudgetYen: &budget, ActualCostYen: 2500},
	}})
	if b := cost.Rows[0].Bars; b[0].TipValue != "—" || b[0].Pct != 0 || b[1].Pct != 50 {
		t.Fatalf("without budget = %+v", b)
	}
	if b := cost.Rows[1].Bars; b[0].TipValue != "¥10,000" || b[0].Pct != 100 || b[1].Pct != 25 {
		t.Fatalf("with budget = %+v", b)
	}
}

// TestProcessChartsDiff は、工程カードの代わりに、ツールチップへ差分と超過、単価未設定の印が出ることを確かめます。
func TestProcessChartsDiff(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	budget := int64(10000)
	cost, effort := srv.processCharts(r, report.Report{Processes: []report.ProcessRow{
		{Name: "設計", BudgetYen: &budget, ActualCostYen: 12500, OverBudget: true, PlannedMinutes: 480, ActualMinutes: 960},
		{Name: "製造", ActualCostYen: 2500, UnsetMinutes: 60, PlannedMinutes: 960, ActualMinutes: 480},
	}})
	for _, c := range []struct{ got, want string }{
		{cost.Rows[0].Bars[0].TipNote, "差分 -¥2,500（超過）"},
		{cost.Rows[0].Bars[1].TipNote, "差分 -¥2,500（超過）"},
		{cost.Rows[1].Bars[1].TipNote, ""},
		{cost.Rows[1].Bars[1].TipValue, "¥2,500 ※"},
		{effort.Rows[0].Bars[1].TipNote, "差分 -1.0 人日（超過）"},
		{effort.Rows[1].Bars[0].TipNote, "差分 1.0 人日"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// TestEffortRowOver は、超過を画面に出す人日で判定し、差分 0.0 人日を超過と出さないことを確かめます。
func TestEffortRowOver(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if row := srv.effortRow(r, "設計", 480, 492); row.Flag != "" || row.Note != "差分 0.0 人日" {
		t.Errorf("same person-days = %+v", row)
	}
	if row := srv.effortRow(r, "設計", 480, 528); row.Flag != "工数超過" || row.Note != "差分 -0.1 人日（超過）" {
		t.Errorf("over = %+v", row)
	}
}

// TestTaskCharts は、工程ごとに1つのグラフになり、目盛りがそろい、超過と差分が出ることを確かめます。
func TestTaskCharts(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	got := srv.taskCharts(r, report.Report{Tasks: []report.TaskRow{
		{ProcessName: "設計", Name: "画面", PlannedMinutes: 480, ActualMinutes: 960},
		{ProcessName: "製造", Name: "受注", PlannedMinutes: 4800},
	}})
	if len(got) != 2 || got[0].Title != "設計" || got[1].Title != "製造" {
		t.Fatalf("charts = %+v", got)
	}
	if a, b := got[0].Ticks[2].Label, got[1].Ticks[2].Label; a != b || a != "10.0 人日" {
		t.Errorf("ticks = %q, %q", a, b)
	}
	if row := got[0].Rows[0]; row.Flag != "工数超過" || row.Bars[1].TipNote != "差分 -1.0 人日（超過）" {
		t.Errorf("over row = %+v", row)
	}
}

// TestChartTicksStayConsistent は、目盛りの文字と位置が合い、同じ値の目盛りが重ならないことを確かめます。
func TestChartTicksStayConsistent(t *testing.T) {
	v := int64(21)
	c := newBarChart("t", []barSeries{{Label: "a", Class: "series-1"}}, []barInput{{Name: "x", Values: []*int64{&v}}}, 0,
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
