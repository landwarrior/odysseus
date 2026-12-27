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
// 各月は BuildWithContext と同じ計算で、その月末までの請負の実績と、その月末（asOf より後なら asOf）までの準委任を数えます。
// 最後の月は BuildWithContext(b, peers, asOf) そのものなので、予実の実績原価と必ず一致します。
// 期間は案件の開始月から asOf の月までです。それより後の日付の請負の実績があれば、その月まで延ばします
// （未来日の実績も予実の実績原価には入るため）。
// 案件が asOf より前に終わっていれば、終了月より後で累計が変わらない月を末尾から除きます。
// どの月に原価が載るか（準委任の計上の決まり）をここで真似ず、計算した結果で決めるためです。
// これで、終了後も続く準委任などの原価は、載った月の点に出ます。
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
	months := calc.CalendarMonths(start, max(asOfDate, lastEntry))
	if len(months) == 0 {
		return nil
	}
	// 終了月より後の月は末尾で除くかもしれないので、その分を足した数だけ計算します。
	endMonth := ""
	if b.Project.EndDate != "" && b.Project.EndDate < asOfDate {
		endMonth = b.Project.EndDate[:min(7, len(b.Project.EndDate))]
	}
	after := 0
	for _, ym := range months {
		if endMonth != "" && ym > endMonth {
			after++
		}
	}
	if keep := maxMonths + after; len(months) > keep {
		months = months[len(months)-keep:]
	}
	out := make([]MonthPoint, 0, len(months))
	for i, ym := range months {
		var rep Report
		if i == len(months)-1 {
			rep = BuildWithContext(b, peers, asOf)
		} else {
			end := monthEnd(ym)
			endDate := end.UTC().Format("2006-01-02")
			upTo := b
			upTo.Entries = nil
			for _, e := range b.Entries {
				if e.WorkDate <= endDate {
					upTo.Entries = append(upTo.Entries, e)
				}
			}
			rep = BuildWithContext(upTo, peers, earlier(end, asOf))
		}
		out = append(out, MonthPoint{Month: ym, ActualCostYen: rep.ActualCostYen, ActualKnown: rep.ActualKnown})
	}
	// 終了月より後で、1つ前の月と累計が同じ月を末尾から除きます。除いた月の値は残る月と同じなので、
	// 最後の点は引き続き予実の実績原価と一致します。
	for n := len(out); endMonth != "" && n >= 2 && out[n-1].Month > endMonth && out[n-1] == withMonth(out[n-2], out[n-1].Month); n = len(out) {
		out = out[:n-1]
	}
	if len(out) > maxMonths {
		out = out[len(out)-maxMonths:]
	}
	return out
}

// withMonth は p の月を ym に替えたものです。月以外が同じかを比べるのに使います。
func withMonth(p MonthPoint, ym string) MonthPoint {
	p.Month = ym
	return p
}

// earlier は a と b のうち早い方です。
func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// monthEnd は ym（YYYY-MM）の末日の正午（UTC）です。日付の境目で前後しないよう正午にしています。
func monthEnd(ym string) time.Time {
	first, err := time.ParseInLocation("2006-01", ym, time.UTC)
	if err != nil {
		return time.Time{}
	}
	return first.AddDate(0, 1, -1).Add(12 * time.Hour)
}
