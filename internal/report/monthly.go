package report

import (
	"time"

	"odysseus/internal/calc"
	"odysseus/internal/store"
)

// MonthPoint は1か月の終わりまでの実績原価の累計です。Month は YYYY-MM です。
// ActualKnown が偽のときは、その月末までに単価の無い実績があり、累計に含めていません。
type MonthPoint struct {
	Month         string
	ActualCostYen int64
	ActualKnown   bool
}

// maxMonths は推移に出す月数の上限です。これより長い案件は直近の分だけ出します。
const maxMonths = 60

// MonthlyActual は b の実績原価の累計を、月末ごとに返します。
// 各月は BuildWithContext と同じ計算で、その月末（当月は asOf）までの実績だけを数えます。
// 期間は案件の開始月から asOf の月までです。案件が asOf より前に終わっていれば、終了月か最後の実績の月までです。
// 開始日が無いときは、最初の実績かアサインの開始の月からです。始まりが分からなければ nil です。
// peers と asOf の意味は BuildWithContext と同じです。
func MonthlyActual(b store.Bundle, peers []store.Bundle, asOf time.Time) []MonthPoint {
	if asOf.IsZero() {
		asOf = time.Now()
	}
	asOfDate := asOf.UTC().Format("2006-01-02")
	earliest, lastEntry := "", ""
	for _, e := range b.Entries {
		if earliest == "" || e.WorkDate < earliest {
			earliest = e.WorkDate
		}
		lastEntry = max(lastEntry, e.WorkDate)
	}
	for _, a := range b.Assignments {
		if a.StartDate != "" && (earliest == "" || a.StartDate < earliest) {
			earliest = a.StartDate
		}
	}
	start := b.Project.StartDate
	if start == "" {
		start = earliest
	}
	end := asOfDate
	if b.Project.EndDate != "" && b.Project.EndDate < asOfDate {
		end = max(b.Project.EndDate, min(lastEntry, asOfDate))
	}
	months := calc.CalendarMonths(start, end)
	if len(months) == 0 {
		return nil
	}
	if len(months) > maxMonths {
		months = months[len(months)-maxMonths:]
	}
	out := make([]MonthPoint, 0, len(months))
	for _, ym := range months {
		cutoff := monthEnd(ym)
		if cutoff.After(asOf) {
			cutoff = asOf
		}
		cutoffDate := cutoff.UTC().Format("2006-01-02")
		upTo := b
		upTo.Entries = nil
		for _, e := range b.Entries {
			if e.WorkDate <= cutoffDate {
				upTo.Entries = append(upTo.Entries, e)
			}
		}
		rep := BuildWithContext(upTo, peers, cutoff)
		out = append(out, MonthPoint{Month: ym, ActualCostYen: rep.ActualCostYen, ActualKnown: rep.ActualKnown})
	}
	return out
}

// monthEnd は ym（YYYY-MM）の末日の正午（UTC）です。日付の境目で前後しないよう正午にしています。
func monthEnd(ym string) time.Time {
	first, err := time.ParseInLocation("2006-01", ym, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return first.AddDate(0, 1, -1).Add(12 * time.Hour)
}
