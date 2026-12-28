package report

import (
	"testing"
	"time"

	"odysseus/internal/store"
)

// TestMonthlyActualAccumulatesHourlyEntries は、請負の実績が月末ごとに累計され、最後の月が Build と一致することを確かめます。
func TestMonthlyActualAccumulatesHourlyEntries(t *testing.T) {
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2026-04-10", EndDate: "2026-09-30", Status: "active"},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造", PlannedMinutes: 4800}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectProcessID: "l", PersonID: "h", RoleID: "pg",
			StartDate: "2026-04-01", EndDate: "2026-09-30", RateKind: store.RateKindHourly,
		}},
		Entries: []store.TimeEntry{
			{ID: "e1", AssignmentID: "a", WorkDate: "2026-04-30", Minutes: 60},
			{ID: "e2", AssignmentID: "a", WorkDate: "2026-06-01", Minutes: 120},
		},
		Rates: []store.Rate{{PersonID: "h", RoleID: "pg", FromDate: "2026-01-01", HourlyYen: store.Yen(6000)}},
	}
	asOf := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	want := []MonthPoint{
		{Month: "2026-04", ActualCostYen: 6000, ActualKnown: true},
		{Month: "2026-05", ActualCostYen: 6000, ActualKnown: true},
		{Month: "2026-06", ActualCostYen: 18000, ActualKnown: true},
	}
	if len(got) != len(want) {
		t.Fatalf("months = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("month %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if total := Build(b, asOf).ActualCostYen; got[len(got)-1].ActualCostYen != total {
		t.Errorf("last month %d != report %d", got[len(got)-1].ActualCostYen, total)
	}
}

// TestMonthlyActualCountsMonthlyRateByMonth は、準委任の原価が経過した月の分だけ累計に入ることを確かめます。
func TestMonthlyActualCountsMonthlyRateByMonth(t *testing.T) {
	order := int64(5000000)
	b := store.Bundle{
		Project: store.Project{ID: "p", Status: "active", OrderAmount: &order},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectID: "p", ProjectProcessID: "l", PersonID: "h", RoleID: "se",
			StartDate: "2026-04-01", EndDate: "2026-06-30", RateKind: store.RateKindMonthly,
		}},
		Rates: []store.Rate{{PersonID: "h", RoleID: "se", FromDate: "2026-01-01", MonthlyYen: store.Yen(300000)}},
	}
	asOf := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	var costs []int64
	for _, p := range got {
		costs = append(costs, p.ActualCostYen)
	}
	want := []int64{300000, 600000, 900000, 900000, 900000}
	if len(costs) != len(want) {
		t.Fatalf("costs = %v, want %v", costs, want)
	}
	for i := range want {
		if costs[i] != want[i] {
			t.Fatalf("costs = %v, want %v", costs, want)
		}
	}
	if got[0].Month != "2026-04" || got[len(got)-1].Month != "2026-08" {
		t.Fatalf("months = %+v", got)
	}
}

// TestMonthlyActualIncludesFutureEntries は、asOf より後の日付の請負実績があっても、
// 最後の月が予実の実績原価と一致し、その月まで推移が延びることを確かめます。
func TestMonthlyActualIncludesFutureEntries(t *testing.T) {
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2026-04-01", EndDate: "2026-09-30", Status: "active"},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造", PlannedMinutes: 4800}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectProcessID: "l", PersonID: "h", RoleID: "pg",
			StartDate: "2026-04-01", EndDate: "2026-09-30", RateKind: store.RateKindHourly,
		}},
		Entries: []store.TimeEntry{
			{ID: "e1", AssignmentID: "a", WorkDate: "2026-04-10", Minutes: 60},
			{ID: "e2", AssignmentID: "a", WorkDate: "2026-07-20", Minutes: 120},
		},
		Rates: []store.Rate{{PersonID: "h", RoleID: "pg", FromDate: "2026-01-01", HourlyYen: store.Yen(6000)}},
	}
	asOf := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	if len(got) != 4 || got[len(got)-1].Month != "2026-07" {
		t.Fatalf("months = %+v", got)
	}
	if got[0].ActualCostYen != 6000 || got[1].ActualCostYen != 6000 {
		t.Fatalf("past months = %+v", got)
	}
	if total := Build(b, asOf).ActualCostYen; got[len(got)-1].ActualCostYen != total || total != 18000 {
		t.Fatalf("last month %d, report %d", got[len(got)-1].ActualCostYen, total)
	}
}

// TestMonthlyActualExtendsPastProjectEndForMonthly は、案件の終了後も準委任が続くとき、
// 推移がその準委任の終わりの月まで延び、終了月の点にそれより後の月の原価が入らないことを確かめます。
func TestMonthlyActualExtendsPastProjectEndForMonthly(t *testing.T) {
	order := int64(5000000)
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2026-04-01", EndDate: "2026-06-30", Status: "active", OrderAmount: &order},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectID: "p", ProjectProcessID: "l", PersonID: "h", RoleID: "se",
			StartDate: "2026-04-01", EndDate: "2026-09-30", RateKind: store.RateKindMonthly,
		}},
		Rates: []store.Rate{{PersonID: "h", RoleID: "se", FromDate: "2026-01-01", MonthlyYen: store.Yen(100000)}},
	}
	asOf := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	var costs []int64
	for _, p := range got {
		costs = append(costs, p.ActualCostYen)
	}
	want := []int64{100000, 200000, 300000, 400000, 500000, 600000}
	if len(costs) != len(want) || got[len(got)-1].Month != "2026-09" {
		t.Fatalf("months = %+v", got)
	}
	for i := range want {
		if costs[i] != want[i] {
			t.Fatalf("costs = %v, want %v", costs, want)
		}
	}
	if total := Build(b, asOf).ActualCostYen; costs[len(costs)-1] != total {
		t.Fatalf("last month %d, report %d", costs[len(costs)-1], total)
	}
}

// TestMonthlyActualIgnoresMonthlyNotStarted は、asOf より後に始まる準委任があっても、
// 終わった案件の推移を asOf の月まで延ばさないことを確かめます。
func TestMonthlyActualIgnoresMonthlyNotStarted(t *testing.T) {
	order := int64(5000000)
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2026-04-01", EndDate: "2026-06-30", Status: "active", OrderAmount: &order},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectID: "p", ProjectProcessID: "l", PersonID: "h", RoleID: "se",
			StartDate: "2027-01-01", EndDate: "2027-03-31", RateKind: store.RateKindMonthly,
		}},
		Rates: []store.Rate{{PersonID: "h", RoleID: "se", FromDate: "2026-01-01", MonthlyYen: store.Yen(100000)}},
	}
	asOf := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	if len(got) != 3 || got[len(got)-1].Month != "2026-06" {
		t.Fatalf("months = %+v", got)
	}
}

// TestMonthlyActualKeepsMonthlyStartingLaterInAsOfMonth は、asOf より後でも同じ月に始まる準委任の原価が
// その月の点に載り、終わった案件の終了月にまとめて載らないことを確かめます。
// 準委任は暦月単位で計上するので、ほかの準委任が asOf までに始まっていれば、asOf の月はまるごと実績になります。
func TestMonthlyActualKeepsMonthlyStartingLaterInAsOfMonth(t *testing.T) {
	order := int64(5000000)
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2026-04-01", EndDate: "2026-06-30", Status: "active", OrderAmount: &order},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{
			{ID: "a1", ProjectID: "p", ProjectProcessID: "l", PersonID: "h1", RoleID: "se",
				StartDate: "2026-04-01", EndDate: "2026-06-30", RateKind: store.RateKindMonthly},
			{ID: "a2", ProjectID: "p", ProjectProcessID: "l", PersonID: "h2", RoleID: "se",
				StartDate: "2026-12-20", EndDate: "2027-01-31", RateKind: store.RateKindMonthly},
		},
		Rates: []store.Rate{
			{PersonID: "h1", RoleID: "se", FromDate: "2026-01-01", MonthlyYen: store.Yen(100000)},
			{PersonID: "h2", RoleID: "se", FromDate: "2026-01-01", MonthlyYen: store.Yen(50000)},
		},
	}
	asOf := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	total := Build(b, asOf).ActualCostYen
	last := got[len(got)-1]
	if total != 350000 || last.Month != "2026-12" || last.ActualCostYen != total {
		t.Fatalf("total %d, months %+v", total, got)
	}
	for _, p := range got {
		if p.Month == "2026-06" && p.ActualCostYen != 300000 {
			t.Fatalf("2026-06 should hold only April-June: %+v", got)
		}
	}
}

// TestMonthlyActualWithoutStart は、開始の手がかりが無い案件では推移を出さないことを確かめます。
func TestMonthlyActualWithoutStart(t *testing.T) {
	b := store.Bundle{Project: store.Project{ID: "p", Status: "active"}}
	if got := MonthlyActual(b, nil, time.Now()); got != nil {
		t.Fatalf("got %+v", got)
	}
}

// TestMonthlyActualStopsAtEndForLongFinishedProject は、何年も前に終わった案件でも、
// 推移が終了月で止まり、最後の点が予実の実績原価と一致することを確かめます。
func TestMonthlyActualStopsAtEndForLongFinishedProject(t *testing.T) {
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2010-01-01", EndDate: "2011-06-30", Status: "done"},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectProcessID: "l", PersonID: "h", RoleID: "pg",
			StartDate: "2010-01-01", EndDate: "2011-06-30", RateKind: store.RateKindHourly,
		}},
		Entries: []store.TimeEntry{
			{ID: "e1", AssignmentID: "a", WorkDate: "2010-03-01", Minutes: 60},
			{ID: "e2", AssignmentID: "a", WorkDate: "2011-06-10", Minutes: 60},
		},
		Rates: []store.Rate{{PersonID: "h", RoleID: "pg", FromDate: "2000-01-01", HourlyYen: store.Yen(6000)}},
	}
	asOf := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	if len(got) != 18 || got[0].Month != "2010-01" || got[len(got)-1].Month != "2011-06" {
		t.Fatalf("months = %d, %+v .. %+v", len(got), got[0], got[len(got)-1])
	}
	if total := Build(b, asOf).ActualCostYen; got[len(got)-1].ActualCostYen != total || total != 12000 {
		t.Errorf("last month %d, report %d", got[len(got)-1].ActualCostYen, total)
	}
}

// TestMonthlyActualKeepsLatestMonthsForLongProject は、開始の古い案件では直近 maxMonths か月だけを出し、
// 最後の点が予実の実績原価と一致することを確かめます。
func TestMonthlyActualKeepsLatestMonthsForLongProject(t *testing.T) {
	b := store.Bundle{
		Project: store.Project{ID: "p", StartDate: "2000-01-01", Status: "active"},
		Lines:   []store.ProcessLine{{ID: "l", ProcessName: "製造"}},
		Assignments: []store.Assignment{{
			ID: "a", ProjectProcessID: "l", PersonID: "h", RoleID: "pg",
			StartDate: "2000-01-01", RateKind: store.RateKindHourly,
		}},
		Entries: []store.TimeEntry{
			{ID: "e1", AssignmentID: "a", WorkDate: "2000-03-01", Minutes: 60},
			{ID: "e2", AssignmentID: "a", WorkDate: "2026-11-10", Minutes: 60},
		},
		Rates: []store.Rate{{PersonID: "h", RoleID: "pg", FromDate: "2000-01-01", HourlyYen: store.Yen(6000)}},
	}
	asOf := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	got := MonthlyActual(b, []store.Bundle{b}, asOf)
	if len(got) != maxMonths || got[0].Month != "2022-01" || got[len(got)-1].Month != "2026-12" {
		t.Fatalf("months = %d, %+v .. %+v", len(got), got[0], got[len(got)-1])
	}
	if got[0].ActualCostYen != 6000 || got[len(got)-1].ActualCostYen != Build(b, asOf).ActualCostYen {
		t.Errorf("first %+v, last %+v", got[0], got[len(got)-1])
	}
}

// TestAsOfUsesLocalDate は、基準日を UTC に直さず、渡した時刻の時間帯の日付で読むことを確かめます。
// 日本の月初の朝 9 時まで、準委任の当月分が載らないことがあったためです。
func TestAsOfUsesLocalDate(t *testing.T) {
	order := int64(1000000)
	b := store.Bundle{
		Project:     store.Project{ID: "p", OrderAmount: &order, StartDate: "2026-04-01"},
		Lines:       []store.ProcessLine{{ID: "l"}},
		Assignments: []store.Assignment{{ID: "a", ProjectProcessID: "l", ProjectID: "p", PersonID: "x", RoleID: "r", StartDate: "2026-04-01", EndDate: "2026-06-30", RateKind: store.RateKindMonthly}},
		Rates:       []store.Rate{{ID: "1", PersonID: "x", RoleID: "r", FromDate: "2026-04-01", MonthlyYen: store.Yen(1000)}},
	}
	for _, offset := range []int{9, 14, -8} {
		asOf := time.Date(2026, 5, 1, 0, 30, 0, 0, time.FixedZone("", offset*3600))
		if got := Build(b, asOf).ActualCostYen; got != 2000 {
			t.Errorf("UTC%+d: cost = %d, want 2000", offset, got)
		}
		points := MonthlyActual(b, []store.Bundle{b}, asOf)
		if len(points) != 2 || points[0].ActualCostYen != 1000 || points[1].Month != "2026-05" || points[1].ActualCostYen != 2000 {
			t.Errorf("UTC%+d: points = %+v", offset, points)
		}
	}
}
