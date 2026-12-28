// Package report は保存済みの明細から予実の数字を組み立てます。
package report

import (
	"time"

	"odysseus/internal/calc"
	"odysseus/internal/store"
	"sort"
)

// Report は1案件の予実です。金額の単位は円、工数の単位は分です。
// GrossMargin は粗利（受注金額 − 実績原価）です。これからの費用は引いていないので、最終の利益ではありません。
// MonthlyCostYen は ActualCostYen のうち準委任の分です。残りが請負の分です。HasMonthly は準委任のアサインがあるとき真です。
// HasHourly は請負のアサインか工程の予算があるとき真です。偽なら、画面は工程ごとの金額を出しません。
// OrderAmount が未設定なら GrossMargin も nil で、画面では未設定と出します。
// ActualKnown が偽のときは、単価の無い人がいて、その分を金額に含めていません。
// UnsetHourlyPeople は時間単価の無い実績がある請負の人、UnsetMonthlyPeople は月間単価の無い準委任の人の名前です（重複なし）。
// UnsetMinutes は請負の、単価の無い実績の分数です。
type Report struct {
	OrderAmount           *int64
	ActualCostYen         int64
	MonthlyCostYen        int64
	HasMonthly            bool
	HasHourly             bool
	GrossMargin           *int64
	ActualKnown           bool
	UnsetMinutes          int64
	PlannedMinutes        int64
	ProcessPlannedMinutes int64
	ActualMinutes         int64
	Processes             []ProcessRow
	Tasks                 []TaskRow
	UnsetHourlyPeople     []string
	UnsetMonthlyPeople    []string
}

// ProcessRow は工程1行の予実です。
// BudgetYen が nil のときは予算が未入力です。予算超過は判定しません。
// OverPlan が真のときは、実績工数が工程の予定工数を超えています。
// 準委任の原価は工程には載せません（案件合計のみ）。
type ProcessRow struct {
	Name           string
	PlannedMinutes int64
	ActualMinutes  int64
	BudgetYen      *int64
	ActualCostYen  int64
	UnsetMinutes   int64
	OverBudget     bool
	OverPlan       bool
}

// TaskRow はタスク1行の見積と実績です。OverPlan が真のときは実績が見積を超えています。
type TaskRow struct {
	ProcessName    string
	Name           string
	PlannedMinutes int64
	ActualMinutes  int64
	OverPlan       bool
}

// Build は b だけから予実を計算します。準委任の按分は b 内の案件・アサインだけで行います。
// 案件横断の按分が必要なら BuildMany か BuildWithContext を使います。
// asOf は準委任の実績原価をどこまで計上するかの基準日です。ゼロ値なら実行時点の日付です。
func Build(b store.Bundle, asOf time.Time) Report {
	return BuildWithContext(b, []store.Bundle{b}, asOf)
}

// BuildMany は bundles 全部を案件横断の準委任按分コンテキストとして、同じ並びに Report を返します。
func BuildMany(bundles []store.Bundle, asOf time.Time) []Report {
	out := make([]Report, len(bundles))
	for i, b := range bundles {
		out[i] = BuildWithContext(b, bundles, asOf)
	}
	return out
}

// BuildWithContext は b の予実を計算します。peers は準委任按分用の他案件（b 自身を含めてよい）です。
// asOf がゼロ値なら実行時点の日付です。
func BuildWithContext(b store.Bundle, peers []store.Bundle, asOf time.Time) Report {
	if asOf.IsZero() {
		asOf = time.Now()
	}
	asOfDate := asOf.UTC().Format("2006-01-02")
	idx := indexRates(b.Rates)
	for _, peer := range peers {
		for _, r := range peer.Rates {
			idx = mergeRate(idx, r)
		}
	}
	entries := map[string][]store.TimeEntry{}
	for _, e := range b.Entries {
		entries[e.AssignmentID] = append(entries[e.AssignmentID], e)
	}
	byLine := map[string][]store.Assignment{}
	for _, a := range b.Assignments {
		byLine[a.ProjectProcessID] = append(byLine[a.ProjectProcessID], a)
	}

	orders := map[string]*int64{}
	var stakes []calc.MonthlyStake
	for _, peer := range peers {
		orders[peer.Project.ID] = peer.Project.OrderAmount
		for _, a := range peer.Assignments {
			if a.RateKind != store.RateKindMonthly {
				continue
			}
			projectID := a.ProjectID
			if projectID == "" {
				projectID = peer.Project.ID
			}
			rate, hasRate := rateAt(idx, a.PersonID, a.RoleID, a.StartDate)
			stake := calc.MonthlyStake{
				PersonID:  a.PersonID,
				ProjectID: projectID,
				StartDate: a.StartDate,
				EndDate:   a.EndDate,
				HasRate:   hasRate && rate.MonthlyYen != nil,
			}
			if stake.HasRate {
				stake.MonthlyYen = *rate.MonthlyYen
			}
			stakes = append(stakes, stake)
		}
	}
	monthlyCosts := calc.MonthlyPersonCosts(stakes, orders, asOfDate)

	rep := Report{
		OrderAmount: b.Project.OrderAmount,
		ActualKnown: true,
	}
	monthlySeen := map[string]bool{}
	unsetHourly := map[string]bool{}
	unsetMonthly := map[string]bool{}

	for _, line := range b.Lines {
		row := ProcessRow{
			Name:           line.ProcessName,
			PlannedMinutes: line.PlannedMinutes,
		}
		rep.ProcessPlannedMinutes += line.PlannedMinutes
		rep.PlannedMinutes += line.PlannedMinutes
		for _, a := range byLine[line.ID] {
			for _, e := range entries[a.ID] {
				row.ActualMinutes += e.Minutes
				rep.ActualMinutes += e.Minutes
			}
			if a.RateKind == store.RateKindMonthly {
				rep.HasMonthly = true
				// 準委任の原価は人ごとに1回だけ足します（複数の工程にいても同じ月額のため）。
				if !monthlySeen[a.PersonID] {
					monthlySeen[a.PersonID] = true
					cost := monthlyCosts[calc.PersonProjectKey(a.PersonID, b.Project.ID)]
					rep.MonthlyCostYen += cost
					rep.ActualCostYen += cost
				}
				rate, hasRate := rateAt(idx, a.PersonID, a.RoleID, a.StartDate)
				if !hasRate || rate.MonthlyYen == nil {
					rep.ActualKnown = false
					if !unsetMonthly[a.PersonID] {
						unsetMonthly[a.PersonID] = true
						rep.UnsetMonthlyPeople = append(rep.UnsetMonthlyPeople, a.PersonName)
					}
				}
				continue
			}

			rep.HasHourly = true
			for _, e := range entries[a.ID] {
				yen, ok := hourlyAt(idx, a.PersonID, a.RoleID, e.WorkDate)
				if !ok {
					row.UnsetMinutes += e.Minutes
					rep.UnsetMinutes += e.Minutes
					rep.ActualKnown = false
					if !unsetHourly[a.PersonID] {
						unsetHourly[a.PersonID] = true
						rep.UnsetHourlyPeople = append(rep.UnsetHourlyPeople, a.PersonName)
					}
					continue
				}
				cost := calc.CostYen(e.Minutes, yen)
				row.ActualCostYen += cost
				rep.ActualCostYen += cost
			}
		}
		if line.BudgetYen != nil {
			rep.HasHourly = true
			row.BudgetYen = line.BudgetYen
			row.OverBudget = row.ActualMinutes > 0 && row.ActualCostYen > *line.BudgetYen
		}
		row.OverPlan = row.ActualMinutes > row.PlannedMinutes
		rep.Processes = append(rep.Processes, row)
	}

	actualByTask := map[string]int64{}
	for _, e := range b.Entries {
		if e.TaskID != "" {
			actualByTask[e.TaskID] += e.Minutes
		}
	}
	for _, task := range b.Tasks {
		actual := actualByTask[task.ID]
		rep.Tasks = append(rep.Tasks, TaskRow{
			ProcessName:    task.ProcessName,
			Name:           task.Name,
			PlannedMinutes: task.PlannedMinutes,
			ActualMinutes:  actual,
			OverPlan:       actual > task.PlannedMinutes,
		})
	}
	if rep.OrderAmount != nil {
		margin := *rep.OrderAmount - rep.ActualCostYen
		rep.GrossMargin = &margin
	}
	return rep
}

// mergeRate は r を idx に足します（同一キーは FromDate 新しい順）。
func mergeRate(idx map[string][]store.Rate, r store.Rate) map[string][]store.Rate {
	if idx == nil {
		idx = map[string][]store.Rate{}
	}
	k := r.PersonID + "\x00" + r.RoleID
	for _, existing := range idx[k] {
		if existing.ID != "" && existing.ID == r.ID {
			return idx
		}
		if existing.ID == "" && existing.FromDate == r.FromDate && existing.PersonID == r.PersonID && existing.RoleID == r.RoleID {
			return idx
		}
	}
	idx[k] = append(idx[k], r)
	sort.Slice(idx[k], func(i, j int) bool {
		return idx[k][i].FromDate > idx[k][j].FromDate
	})
	return idx
}

// indexRates は rates を、人材と役割の組ごとに、適用開始日の新しい順へ並べます。
func indexRates(rates []store.Rate) map[string][]store.Rate {
	m := map[string][]store.Rate{}
	for _, r := range rates {
		k := r.PersonID + "\x00" + r.RoleID
		m[k] = append(m[k], r)
	}
	for k := range m {
		sort.Slice(m[k], func(i, j int) bool {
			return m[k][i].FromDate > m[k][j].FromDate
		})
	}
	return m
}

// rateAt は idx から、personID と roleID について date 以前で最も新しい単価を返します。
func rateAt(idx map[string][]store.Rate, personID, roleID, date string) (store.Rate, bool) {
	for _, r := range idx[personID+"\x00"+roleID] {
		if r.FromDate <= date {
			return r, true
		}
	}
	return store.Rate{}, false
}

// hourlyAt は idx から、personID と roleID について date 以前で最も新しい時間単価を返します。
// 該当が無いとき、または時間単価が未設定のときは false です。0 円は有効です。
func hourlyAt(idx map[string][]store.Rate, personID, roleID, date string) (int64, bool) {
	r, ok := rateAt(idx, personID, roleID, date)
	if !ok || r.HourlyYen == nil {
		return 0, false
	}
	return *r.HourlyYen, true
}
