package web

import (
	"math"
	"net/http"
	"strconv"

	"odysseus/internal/calc"
	"odysseus/internal/report"
)

// グラフは SVG で描きます。CSP で style 属性が使えないため、幅と位置は SVG の属性（% か px）で渡します。
// 色は CSS のクラスで付け、ライトとダークで切り替えます。

// meterView は値を上限と比べる横棒1本です。FillPct と LimitPct は棒全体に対する % です。
// 上限を超えたときは値の位置を右端にし、上限の位置に切れ目を入れます（切れ目より先が超過分）。
// HasLimit が偽（上限が 0 以下）のときは棒を出しません。
type meterView struct {
	Label    string
	Value    string
	FillPct  float64
	LimitPct float64
	Over     bool
	HasLimit bool
}

// newMeter は value を limit と比べる横棒です。label は棒の名前、文言は r の利用者の言語です。
func (s *Server) newMeter(r *http.Request, label string, value, limit int64) meterView {
	m := meterView{Label: label, HasLimit: limit > 0}
	if !m.HasLimit {
		m.Value = "—"
		return m
	}
	percent := int64(math.Round(float64(value) * 100 / float64(limit)))
	m.Over = value > limit
	if m.Over {
		m.FillPct = 100
		m.LimitPct = float64(limit) * 100 / float64(value)
		m.Value = s.T(r, "chart.percent_over", "pct", strconv.FormatInt(percent, 10))
		return m
	}
	m.FillPct = float64(value) * 100 / float64(limit)
	m.LimitPct = 100
	m.Value = s.T(r, "chart.percent", "pct", strconv.FormatInt(percent, 10))
	return m
}

// homeMeters はホームのカードに出す、原価と工数の2本です。
func (s *Server) homeMeters(r *http.Request, rep report.Report) []meterView {
	return []meterView{
		// 実績原価は受注金額と比べます。予算は準委任を含まず、請負と準委任を含む実績原価と範囲がそろわないためです。
		// 受注金額が未設定なら棒は出しません。
		s.newMeter(r, s.T(r, "chart.cost_vs_order"), rep.ActualCostYen, orderYen(rep.OrderAmount)),
		// 工数は予実画面と同じく、画面に出す人日どうしで比べます。
		s.newMeter(r, s.T(r, "chart.effort_vs_plan"), s.tenths(rep.ActualMinutes), s.tenths(rep.PlannedMinutes)),
	}
}

// orderYen は受注金額 amount の円です。未設定（nil）なら 0 です。
func orderYen(amount *int64) int64 {
	if amount == nil {
		return 0
	}
	return *amount
}

// barSeries は横棒グラフの系列1つです。Class は色を決める CSS クラス（series-1 など）です。
type barSeries struct {
	Label string
	Class string
}

// barMark は横棒1本です。Y は棒の上端（px）、Pct は幅（%）です。
// TipValue と TipLabel はツールチップに出す値と名前（行の名前と系列名）です。
// TipNote はその下に出す補足（差分など）です。空なら出しません。
type barMark struct {
	Class    string
	Y        int
	Pct      float64
	TipValue string
	TipLabel string
	TipNote  string
}

// barRow は1行（工程・タスク）分の棒の組です。NameY は名前の行の上端（px）です。
// Flag が空でないときは、名前の横に超過の印として出します。
type barRow struct {
	Name  string
	NameY int
	Flag  string
	Bars  []barMark
}

// barInput は横棒グラフの1行の元の値です。Values は系列の順で、最後が実績です。
// Flag は名前の横に出す超過の印、Note はツールチップに出す補足（差分など）、LastMark は実績の値に付ける印です。どれも空なら出しません。
type barInput struct {
	Name     string
	Flag     string
	Note     string
	LastMark string
	Values   []*int64
}

// chartTick は軸の目盛り1つです。Pct は横位置（%）、Anchor は SVG の text-anchor です。
type chartTick struct {
	Pct    float64
	Label  string
	Anchor string
}

// barChart は工程・タスクごとの横棒グラフです。全部の行で同じ目盛りを使います。
// Height は SVG の高さ（px）で、目盛りの文字の帯を含みます。AxisY は目盛りの文字の基線です。
type barChart struct {
	Title  string
	Series []barSeries
	Rows   []barRow
	Ticks  []chartTick
	Height int
	PlotH  int
	AxisY  int
}

// 横棒グラフの寸法（px）です。棒は 10px、棒の間は 2px、名前の行は 22px です。
const (
	barThick   = 10
	barGap     = 2
	barNameH   = 22
	barRowGap  = 14
	barAxisPad = 18
)

// newBarChart は rows の値（行×系列）から横棒グラフを組み立てます。
// top は目盛りの上端の下限で、別のグラフと目盛りをそろえるときに渡します（要らなければ 0）。format は値を文字にする関数です。
// 値が nil（未入力）の棒は、幅を 0 にしてツールチップに「—」と出します。
func newBarChart(title string, series []barSeries, rows []barInput, top int64, format func(int64) string) barChart {
	for _, in := range rows {
		for _, v := range in.Values {
			if v != nil {
				top = max(top, *v)
			}
		}
	}
	scale := niceCeil(top)
	c := barChart{Title: title, Series: series}
	y := 0
	for _, in := range rows {
		row := barRow{Name: in.Name, NameY: y, Flag: in.Flag}
		y += barNameH
		for j, v := range in.Values {
			mark := barMark{
				Class:    series[j].Class,
				Y:        y,
				TipValue: "—",
				TipLabel: in.Name + " · " + series[j].Label,
				TipNote:  in.Note,
			}
			if v != nil {
				mark.Pct = pctOf(*v, scale)
				mark.TipValue = format(*v)
				if j == len(in.Values)-1 {
					mark.TipValue += in.LastMark
				}
			}
			row.Bars = append(row.Bars, mark)
			y += barThick + barGap
		}
		y += barRowGap - barGap
		c.Rows = append(c.Rows, row)
	}
	c.PlotH = y
	c.AxisY = y + barAxisPad - 4
	c.Height = y + barAxisPad
	// 中ほどの目盛りは、割り切れない上端（2.5 人日など）でも文字と位置が合うよう、切り捨てた値の位置に置きます。
	c.Ticks = []chartTick{
		{Pct: 0, Label: format(0), Anchor: "start"},
		{Pct: pctOf(scale/2, scale), Label: format(scale / 2), Anchor: "middle"},
		{Pct: 100, Label: format(scale), Anchor: "end"},
	}
	return c
}

// processCharts は予実の画面に出す、工程ごとの原価と工数の横棒グラフです。
func (s *Server) processCharts(r *http.Request, rep report.Report) (cost, effort barChart) {
	var costs, efforts []barInput
	for _, p := range rep.Processes {
		row := barInput{
			Name:   p.Name,
			Flag:   flagIf(p.OverBudget, s.T(r, "chart.over_budget")),
			Values: []*int64{p.BudgetYen, &p.ActualCostYen},
			// 単価が未設定の実績は金額に含めていないので、印を付けます。
			LastMark: flagIf(p.UnsetMinutes > 0, " ※"),
		}
		if p.BudgetYen != nil {
			row.Note = s.diffText(r, calc.FormatYen(*p.BudgetYen-p.ActualCostYen), p.OverBudget)
		}
		costs = append(costs, row)
		efforts = append(efforts, s.effortRow(r, p.Name, p.PlannedMinutes, p.ActualMinutes))
	}
	costSeries := []barSeries{
		{Label: s.T(r, "projects.budget"), Class: "series-1"},
		{Label: s.T(r, "report.actual_cost"), Class: "series-2"},
	}
	cost = newBarChart(s.T(r, "chart.process_cost"), costSeries, costs, 0, calc.FormatYen)
	effort = newBarChart(s.T(r, "chart.process_effort"), s.effortSeries(r), efforts, 0, s.tenthsText(r))
	return cost, effort
}

// taskCharts は予実の画面に出す、タスクごとの工数の横棒グラフです。工程ごとに1つで、題名は工程名です。
// 工程をまたいで棒の長さを比べられるよう、目盛りは全工程でそろえます。
func (s *Server) taskCharts(r *http.Request, rep report.Report) []barChart {
	var top int64
	for _, task := range rep.Tasks {
		top = max(top, s.tenths(task.PlannedMinutes), s.tenths(task.ActualMinutes))
	}
	var charts []barChart
	for _, group := range groupTasks(rep.Tasks) {
		var rows []barInput
		for _, task := range group.Tasks {
			rows = append(rows, s.effortRow(r, task.Name, task.PlannedMinutes, task.ActualMinutes))
		}
		charts = append(charts, newBarChart(group.ProcessName, s.effortSeries(r), rows, top, s.tenthsText(r)))
	}
	return charts
}

// effortSeries は予定工数と実績工数の系列です。
func (s *Server) effortSeries(r *http.Request) []barSeries {
	return []barSeries{
		{Label: s.T(r, "chart.planned_effort"), Class: "series-1"},
		{Label: s.T(r, "chart.actual_effort"), Class: "series-2"},
	}
}

// effortRow は予定と実績の工数を比べる1行です。差分も超過も、画面に出す人日どうしで比べます。
// 分で比べると、同じ人日に見えるのに超過と出ることがあるためです。
func (s *Server) effortRow(r *http.Request, name string, plannedMinutes, actualMinutes int64) barInput {
	planned, actual := s.tenths(plannedMinutes), s.tenths(actualMinutes)
	over := actual > planned
	return barInput{
		Name:   name,
		Flag:   flagIf(over, s.T(r, "chart.over_plan")),
		Note:   s.diffText(r, s.tenthsText(r)(planned-actual), over),
		Values: []*int64{&planned, &actual},
	}
}

// tenths は minutes を 0.1 人日の個数にします。分のままだと目盛りが半端な人日になるためです。
func (s *Server) tenths(minutes int64) int64 {
	return calc.PersonDayTenths(minutes, s.cfg.StandardMinutes)
}

// tenthsText は 0.1 人日の個数を「n.n 人日」の文字にする関数を返します。
func (s *Server) tenthsText(r *http.Request) func(int64) string {
	return func(tenths int64) string {
		return s.T(r, "chart.pdays", "pdays", calc.FormatPersonDayTenths(tenths))
	}
}

// diffText はツールチップに出す差分の文です。value は予算・予定から実績を引いた値です。
// over のときは超過と添えます。
func (s *Server) diffText(r *http.Request, value string, over bool) string {
	if over {
		return s.T(r, "chart.diff_over", "value", value)
	}
	return s.T(r, "chart.diff", "value", value)
}

// flagIf は on のときだけ label を返します。
func flagIf(on bool, label string) string {
	if on {
		return label
	}
	return ""
}

// linePoint は折れ線の点1つです。XPct は横位置（%）、X は viewBox 上の横位置、Y は縦位置（px）です。
// ツールチップには Value を値、Month を名前として出します。
type linePoint struct {
	XPct  float64
	X     float64
	Y     float64
	Month string
	Value string
}

// yTick は縦軸の目盛り1つです。Y は縦位置（px）です。
type yTick struct {
	Y     float64
	Label string
}

// lineChart は実績原価の累計の推移です。受注金額は横線で重ねます。
// Path は折れ線の SVG パスで、横は 0〜1000 の viewBox、縦は px です。
// Labels と SparseLabels は横軸に出す月です。多いと重なるので間引きます。
// 広い画面では Labels、狭い画面では SparseLabels を出します（CSS で切り替え）。
type lineChart struct {
	Title        string
	Points       []linePoint
	Labels       []chartTick
	SparseLabels []chartTick
	YTicks       []yTick
	Path         string
	PlotH        int
	HasOrder     bool
	OrderY       float64
	OrderLabel   string
	Last         linePoint
	Unknown      bool
}

// 折れ線グラフの寸法（px）です。上に終点の値を書く余白を取ります。
const (
	lineTop   = 24
	linePlotH = 220
	// lineInset は左右の端の点が欠けないよう、横方向に空ける割合（%）です。
	lineInset = 3.0
	// maxXLabels と sparseXLabels は横軸に出す月の数の目安です。前者は広い画面、後者は狭い画面用です。
	maxXLabels    = 6
	sparseXLabels = 3
)

// newLineChart は points（月末ごとの累計）と受注金額 orderYen から折れ線グラフを組み立てます。
// 横線を受注金額にするのは、累計が請負と準委任を含み、予算は準委任を含まないためです。
// orderYen が 0 以下（受注金額が未設定）なら横線は出しません。
func (s *Server) newLineChart(r *http.Request, points []report.MonthPoint, orderYen int64) lineChart {
	c := lineChart{Title: s.T(r, "chart.monthly_cost"), PlotH: linePlotH}
	if len(points) == 0 {
		return c
	}
	top := max(orderYen, 0)
	for _, p := range points {
		top = max(top, p.ActualCostYen)
		c.Unknown = c.Unknown || !p.ActualKnown
	}
	scale := niceCeil(top)
	yOf := func(v int64) float64 {
		return float64(lineTop) + float64(linePlotH-lineTop)*(1-float64(v)/float64(scale))
	}
	for i, p := range points {
		x := 50.0
		if len(points) > 1 {
			x = lineInset + (100-2*lineInset)*float64(i)/float64(len(points)-1)
		}
		value := calc.FormatYen(p.ActualCostYen)
		if !p.ActualKnown {
			value += " ※"
		}
		pt := linePoint{XPct: x, X: x * 10, Y: yOf(p.ActualCostYen), Month: p.Month, Value: value}
		c.Points = append(c.Points, pt)
		if i == 0 {
			c.Path = "M" + num(pt.X) + " " + num(pt.Y)
		} else {
			c.Path += " L" + num(pt.X) + " " + num(pt.Y)
		}
	}
	c.Labels = monthLabels(c.Points, maxXLabels)
	c.SparseLabels = monthLabels(c.Points, sparseXLabels)
	c.Last = c.Points[len(c.Points)-1]
	if orderYen > 0 {
		c.HasOrder = true
		c.OrderY = yOf(orderYen)
		c.OrderLabel = s.T(r, "chart.order_line", "yen", calc.FormatYen(orderYen))
	}
	// 上端が小さいと割った値が重なるので、同じ値の目盛りは1つだけにします。
	prev := int64(-1)
	for i := 0; i <= 4; i++ {
		v := scale * int64(i) / 4
		if v == prev {
			continue
		}
		prev = v
		c.YTicks = append(c.YTicks, yTick{Y: yOf(v), Label: calc.FormatYen(v)})
	}
	return c
}

// monthLabels は points から、横軸に出す月を最大 limit 個ほど等間隔に選びます。最後の月は必ず入れます。
// 最後の月が1つ前と近すぎるときは、1つ前を外して重なりを避けます。両端の文字は内側へ寄せます。
func monthLabels(points []linePoint, limit int) []chartTick {
	step := (len(points) + limit - 1) / limit
	var out []chartTick
	for i, p := range points {
		if i%step == 0 || i == len(points)-1 {
			out = append(out, chartTick{Pct: p.XPct, Label: p.Month, Anchor: "middle"})
		}
	}
	if n := len(out); n >= 3 && out[n-1].Pct-out[n-2].Pct < (100-2*lineInset)/float64(limit)/1.5 {
		out = append(out[:n-2], out[n-1])
	}
	if len(out) > 1 {
		out[0].Anchor = "start"
		out[len(out)-1].Anchor = "end"
	}
	return out
}

// niceCeil は n 以上で、1・2・2.5・4・5 の10のべき乗倍のうち最小の数です。目盛りの上端に使います。
// n が 0 以下なら 1 です。
func niceCeil(n int64) int64 {
	if n <= 0 {
		return 1
	}
	pow := int64(1)
	for pow*10 <= n {
		pow *= 10
	}
	for _, f := range []float64{1, 2, 2.5, 4, 5, 10} {
		v := f * float64(pow)
		// 2.5 は 10 以上でないと整数にならないので、小さい値では使いません。
		if v != math.Trunc(v) {
			continue
		}
		if int64(v) >= n {
			return int64(v)
		}
	}
	return pow * 10
}

// pctOf は v が scale の何 % かです。
func pctOf(v, scale int64) float64 {
	if scale <= 0 {
		return 0
	}
	return float64(v) * 100 / float64(scale)
}

// num は SVG の座標を小数2桁までの文字にします。
func num(f float64) string {
	return strconv.FormatFloat(f, 'f', 2, 64)
}
