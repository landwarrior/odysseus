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
// 終了済みの案件では、累計が変わりえない月（changeBound より後）はそもそも計算しません。
// 計算は新しい月からさかのぼり、maxMonths 件で止めます。
// 開始日が無いときは、最初の実績かアサインの開始の月からです。始まりが分からなければ nil です。
// peers と asOf の意味は BuildWithContext と同じです。
func MonthlyActual(b store.Bundle, peers []store.Bundle, asOf time.Time) []MonthPoint {
	if asOf.IsZero() {
		asOf = time.Now()
	}
	asOfDate := asOf.Format("2006-01-02")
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
	last := max(asOfDate, lastEntry)
	endMonth := ""
	if b.Project.EndDate != "" && b.Project.EndDate < asOfDate {
		endMonth = b.Project.EndDate[:min(7, len(b.Project.EndDate))]
		last = max(min(last, changeBound(b, asOfDate, lastEntry)), start)
	}
	months := calc.CalendarMonths(start, last)
	if len(months) == 0 {
		return nil
	}
	// 新しい月からさかのぼって計算し、maxMonths 件そろったら止めます。古い開始日や遠い未来日の実績があっても、
	// 計算する回数が表示する月数を大きく超えないようにするためです。
	// 終了月より後で、1つ前の月と累計が同じ月は末尾から除きます（droppable の間は、新しい方の点を古い方で置き換えます）。
	// 除いた月の値は残る月と同じなので、最後の点は引き続き予実の実績原価と一致します。
	rev := make([]MonthPoint, 0, min(len(months), maxMonths))
	droppable := endMonth != ""
	for i := len(months) - 1; i >= 0 && (len(rev) < maxMonths || droppable); i-- {
		p := monthPoint(b, peers, asOf, months[i], i == len(months)-1)
		if droppable && len(rev) == 1 && rev[0].Month > endMonth && rev[0] == withMonth(p, rev[0].Month) {
			rev[0] = p
			continue
		}
		if len(rev) == 1 {
			droppable = false
		}
		if len(rev) < maxMonths {
			rev = append(rev, p)
		}
	}
	out := make([]MonthPoint, len(rev))
	for i, p := range rev {
		out[len(rev)-1-i] = p
	}
	return out
}

// changeBound は、終了済みの案件 b で累計が変わりうる最後の日（YYYY-MM-DD）の、ゆるい上限です。
// 終了日、最後の実績の日、asOfDate までに始まる月を持つ準委任の終わり（無ければ asOfDate）のうち最も遅い日です。
// 計算する月を減らすためだけに使います。どの月に原価が載るかは、計算した結果で決めます。
func changeBound(b store.Bundle, asOfDate, lastEntry string) string {
	bound := max(b.Project.EndDate, lastEntry)
	for _, a := range b.Assignments {
		if a.RateKind != store.RateKindMonthly || a.StartDate == "" || a.StartDate[:min(7, len(a.StartDate))] > asOfDate[:7] {
			continue
		}
		end := asOfDate
		if a.EndDate != "" {
			end = min(end, a.EndDate)
		}
		bound = max(bound, end)
	}
	return bound
}

// monthPoint は ym（YYYY-MM）の月末までの累計です。isLast のときは BuildWithContext(b, peers, asOf) そのものです。
func monthPoint(b store.Bundle, peers []store.Bundle, asOf time.Time, ym string, isLast bool) MonthPoint {
	var rep Report
	if isLast {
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
	return MonthPoint{Month: ym, ActualCostYen: rep.ActualCostYen, ActualKnown: rep.ActualKnown}
}

// withMonth は p の月を ym に替えたものです。月以外が同じかを比べるのに使います。
func withMonth(p MonthPoint, ym string) MonthPoint {
	p.Month = ym
	return p
}

// earlier は a と b のうち、それぞれの時間帯の日付が早い方です。
func earlier(a, b time.Time) time.Time {
	if a.Format("2006-01-02") < b.Format("2006-01-02") {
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
