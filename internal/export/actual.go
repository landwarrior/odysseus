// Package export は画面やファイル向けの出力を組み立てます。データベースは知りません。
package export

import (
	"fmt"
	"io"
	"sort"
	"time"
	"unicode"

	"odysseus/internal/calc"
	"odysseus/internal/store"

	"github.com/xuri/excelize/v2"
)

// Excel 出力の標準フォントです。
const defaultFontName = "BIZ UDゴシック"

// ActualMonth は1人・1か月分の実績 Excel の中身です。Minutes の単位は分です。
type ActualMonth struct {
	YearMonth  string
	PersonCode string
	PersonName string
	Days       []string // YYYY-MM-DD（月初〜月末）
	Summary    []ActualSummaryRow
	Detail     []ActualDetailRow
}

// ActualSummaryRow は案件1行です。Minutes は Days と同じ長さです。
type ActualSummaryRow struct {
	ProjectCode string
	ProjectName string
	Minutes     []int64
}

// ActualDetailRow は案件の工程・タスク1行です。Minutes は Days と同じ長さです。
// TaskName が空のときはタスク未分割（工程直下）の実績です。
type ActualDetailRow struct {
	ProjectCode string
	ProjectName string
	ProcessName string
	TaskName    string
	Minutes     []int64
}

// BuildActualMonth は entries を、days の横軸に合わせたサマリ／詳細へまとめます。
// 月内に実績が無い案件・タスク行は出しません。days は月初から月末までです。
func BuildActualMonth(personCode, personName, yearMonth string, days []string, entries []store.ActualEntry) ActualMonth {
	dayIndex := map[string]int{}
	for i, d := range days {
		dayIndex[d] = i
	}
	type summaryAcc struct {
		code, name string
		minutes    []int64
	}
	type detailAcc struct {
		code, name, process, task string
		minutes                   []int64
	}
	summaries := map[string]*summaryAcc{}
	details := map[string]*detailAcc{}
	var summaryOrder []string
	var detailOrder []string

	for _, e := range entries {
		idx, ok := dayIndex[e.WorkDate]
		if !ok || e.Minutes <= 0 {
			continue
		}
		sum, exists := summaries[e.ProjectID]
		if !exists {
			sum = &summaryAcc{
				code: e.ProjectCode, name: e.ProjectName,
				minutes: make([]int64, len(days)),
			}
			summaries[e.ProjectID] = sum
			summaryOrder = append(summaryOrder, e.ProjectID)
		}
		sum.minutes[idx] += e.Minutes

		taskKey := e.TaskID
		if taskKey == "" {
			taskKey = "_"
		}
		detailKey := e.ProjectID + "|" + e.ProcessName + "|" + taskKey
		det, exists := details[detailKey]
		if !exists {
			det = &detailAcc{
				code: e.ProjectCode, name: e.ProjectName,
				process: e.ProcessName, task: e.TaskName,
				minutes: make([]int64, len(days)),
			}
			details[detailKey] = det
			detailOrder = append(detailOrder, detailKey)
		}
		det.minutes[idx] += e.Minutes
	}

	sort.SliceStable(summaryOrder, func(i, j int) bool {
		a, b := summaries[summaryOrder[i]], summaries[summaryOrder[j]]
		if a.code != b.code {
			return a.code < b.code
		}
		return a.name < b.name
	})
	sort.SliceStable(detailOrder, func(i, j int) bool {
		a, b := details[detailOrder[i]], details[detailOrder[j]]
		if a.code != b.code {
			return a.code < b.code
		}
		if a.process != b.process {
			return a.process < b.process
		}
		return a.task < b.task
	})

	out := ActualMonth{
		YearMonth: yearMonth, PersonCode: personCode, PersonName: personName, Days: days,
	}
	for _, id := range summaryOrder {
		s := summaries[id]
		out.Summary = append(out.Summary, ActualSummaryRow{
			ProjectCode: s.code, ProjectName: s.name, Minutes: s.minutes,
		})
	}
	for _, key := range detailOrder {
		d := details[key]
		out.Detail = append(out.Detail, ActualDetailRow{
			ProjectCode: d.code, ProjectName: d.name,
			ProcessName: d.process, TaskName: d.task, Minutes: d.minutes,
		})
	}
	return out
}

// MonthDays は yearMonth（YYYY-MM）の月初から月末までの日付（YYYY-MM-DD）を返します。
func MonthDays(yearMonth string) ([]string, error) {
	start, err := time.ParseInLocation("2006-01", yearMonth, time.Local)
	if err != nil {
		return nil, err
	}
	end := start.AddDate(0, 1, 0)
	var days []string
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		days = append(days, d.Format("2006-01-02"))
	}
	return days, nil
}

// Labels は Excel に書くシート名と見出しです。画面の表示言語の文を、呼び出し側で詰めて渡します。
// Meta は 1 行目の説明（人材・対象月・単位）で、差し込みまで済ませた文です。
// Unclassified はタスク未分割の実績の行に出す名前です。
type Labels struct {
	SummarySheet string
	DetailSheet  string
	Meta         string
	ProjectCode  string
	ProjectName  string
	Process      string
	Task         string
	Total        string
	Unclassified string
}

// WriteActualMonthXLSX は data を xlsx として w へ書き出します。シートは案件別のサマリとタスク別の詳細で、
// 名前と見出しは labels の文です。holidays は YYYY-MM-DD の祝日・休業日です。土日とあわせて日付見出しを赤にします。
// セルの工数は時間（分÷60）です。0 の日は空欄にします。
func WriteActualMonthXLSX(w io.Writer, data ActualMonth, holidays []string, labels Labels) error {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetDefaultFont(defaultFontName); err != nil {
		return err
	}
	redStyle, err := newRedDayHeaderStyle(f)
	if err != nil {
		return err
	}
	holidaySet := holidayDateSet(holidays)

	summary := labels.SummarySheet
	detail := labels.DetailSheet
	if err := f.SetSheetName("Sheet1", summary); err != nil {
		return err
	}
	if _, err := f.NewSheet(detail); err != nil {
		return err
	}
	// NewSheet は sheetFormatPr を付けない。空行が Excel 既定の 18.75 になるのを防ぐ。
	rowH := 15.0
	if err := f.SetSheetProps(detail, &excelize.SheetPropsOptions{DefaultRowHeight: &rowH}); err != nil {
		return err
	}

	if err := writeSummarySheet(f, summary, labels, data, redStyle, holidaySet); err != nil {
		return err
	}
	if err := writeDetailSheet(f, detail, labels, data, redStyle, holidaySet); err != nil {
		return err
	}
	f.SetActiveSheet(0)
	return f.Write(w)
}

func writeSummarySheet(f *excelize.File, sheet string, labels Labels, data ActualMonth, redStyle int, holidays map[string]bool) error {
	if err := f.SetCellValue(sheet, "A1", labels.Meta); err != nil {
		return err
	}
	labelHeaders := []string{labels.ProjectCode, labels.ProjectName}
	for i, h := range labelHeaders {
		if err := f.SetCellValue(sheet, cellName(i+1, 3), h); err != nil {
			return err
		}
	}
	dayStart := len(labelHeaders) + 1
	if err := writeDayHeaders(f, sheet, 3, dayStart, data.Days, redStyle, holidays); err != nil {
		return err
	}
	totalCol := dayStart + len(data.Days)
	if err := f.SetCellValue(sheet, cellName(totalCol, 3), labels.Total); err != nil {
		return err
	}

	cols := make([][]string, totalCol)
	cols[0] = []string{labelHeaders[0]}
	cols[1] = []string{labelHeaders[1]}
	for i, d := range data.Days {
		cols[dayStart-1+i] = []string{dayLabel(d)}
	}
	cols[totalCol-1] = []string{labels.Total}

	for i, row := range data.Summary {
		r := 4 + i
		if err := f.SetCellValue(sheet, cellName(1, r), row.ProjectCode); err != nil {
			return err
		}
		if err := f.SetCellValue(sheet, cellName(2, r), row.ProjectName); err != nil {
			return err
		}
		cols[0] = append(cols[0], row.ProjectCode)
		cols[1] = append(cols[1], row.ProjectName)
		var total int64
		for j, minutes := range row.Minutes {
			total += minutes
			if minutes <= 0 {
				continue
			}
			hours := calc.FormatHours(minutes)
			if err := setHours(f, sheet, cellName(dayStart+j, r), hours); err != nil {
				return err
			}
			cols[dayStart-1+j] = append(cols[dayStart-1+j], hours)
		}
		if total > 0 {
			hours := calc.FormatHours(total)
			if err := setHours(f, sheet, cellName(totalCol, r), hours); err != nil {
				return err
			}
			cols[totalCol-1] = append(cols[totalCol-1], hours)
		}
	}
	return fitTextColumns(f, sheet, 1, cols)
}

func writeDetailSheet(f *excelize.File, sheet string, labels Labels, data ActualMonth, redStyle int, holidays map[string]bool) error {
	if err := f.SetCellValue(sheet, "A1", labels.Meta); err != nil {
		return err
	}
	labelHeaders := []string{labels.ProjectCode, labels.ProjectName, labels.Process, labels.Task}
	for i, h := range labelHeaders {
		if err := f.SetCellValue(sheet, cellName(i+1, 3), h); err != nil {
			return err
		}
	}
	dayStart := len(labelHeaders) + 1
	if err := writeDayHeaders(f, sheet, 3, dayStart, data.Days, redStyle, holidays); err != nil {
		return err
	}
	totalCol := dayStart + len(data.Days)
	if err := f.SetCellValue(sheet, cellName(totalCol, 3), labels.Total); err != nil {
		return err
	}

	cols := make([][]string, totalCol)
	for i, h := range labelHeaders {
		cols[i] = []string{h}
	}
	for i, d := range data.Days {
		cols[dayStart-1+i] = []string{dayLabel(d)}
	}
	cols[totalCol-1] = []string{labels.Total}

	for i, row := range data.Detail {
		r := 4 + i
		vals := []string{row.ProjectCode, row.ProjectName, row.ProcessName, displayTaskName(row.TaskName, labels.Unclassified)}
		for c, v := range vals {
			if err := f.SetCellValue(sheet, cellName(c+1, r), v); err != nil {
				return err
			}
			cols[c] = append(cols[c], v)
		}
		var total int64
		for j, minutes := range row.Minutes {
			total += minutes
			if minutes <= 0 {
				continue
			}
			hours := calc.FormatHours(minutes)
			if err := setHours(f, sheet, cellName(dayStart+j, r), hours); err != nil {
				return err
			}
			cols[dayStart-1+j] = append(cols[dayStart-1+j], hours)
		}
		if total > 0 {
			hours := calc.FormatHours(total)
			if err := setHours(f, sheet, cellName(totalCol, r), hours); err != nil {
				return err
			}
			cols[totalCol-1] = append(cols[totalCol-1], hours)
		}
	}
	return fitTextColumns(f, sheet, 1, cols)
}

// displayTaskName は name が空（タスク未分割）なら unclassified を返します。
func displayTaskName(name, unclassified string) string {
	if name == "" {
		return unclassified
	}
	return name
}

func writeDayHeaders(f *excelize.File, sheet string, row, startCol int, days []string, redStyle int, holidays map[string]bool) error {
	for i, d := range days {
		axis := cellName(startCol+i, row)
		if err := f.SetCellValue(sheet, axis, dayLabel(d)); err != nil {
			return err
		}
		if isRedDay(d, holidays) {
			if err := f.SetCellStyle(sheet, axis, axis, redStyle); err != nil {
				return err
			}
		}
	}
	return nil
}

func newRedDayHeaderStyle(f *excelize.File) (int, error) {
	return f.NewStyle(&excelize.Style{
		Font: &excelize.Font{
			Family: defaultFontName,
			Size:   11,
			Color:  "FF0000",
		},
	})
}

func holidayDateSet(holidays []string) map[string]bool {
	set := make(map[string]bool, len(holidays))
	for _, d := range holidays {
		if d != "" {
			set[d] = true
		}
	}
	return set
}

// isRedDay は土日、または祝日・休業日マスタの日なら真です。
func isRedDay(date string, holidays map[string]bool) bool {
	if holidays[date] {
		return true
	}
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return false
	}
	w := t.Weekday()
	return w == time.Saturday || w == time.Sunday
}

func setHours(f *excelize.File, sheet, axis, hours string) error {
	// SetCellValue(float) / SetCellFloat は使わない（書式付きセルになりやすい）。
	// SetCellDefault ならスタイル ID 0（標準）のまま数値が入る。
	return f.SetCellDefault(sheet, axis, hours)
}

func dayLabel(date string) string {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return date
	}
	return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
}

// fitTextColumns は startCol からの各列を、中身が収まる幅にします。
func fitTextColumns(f *excelize.File, sheet string, startCol int, cols [][]string) error {
	for i, values := range cols {
		maxW := 0.0
		for _, v := range values {
			if w := textDisplayWidth(v); w > maxW {
				maxW = w
			}
		}
		width := maxW + 1.5
		if width < 3 {
			width = 3
		}
		if width > 60 {
			width = 60
		}
		name, err := excelize.ColumnNumberToName(startCol + i)
		if err != nil {
			return err
		}
		if err := f.SetColWidth(sheet, name, name, width); err != nil {
			return err
		}
	}
	return nil
}

// textDisplayWidth は Excel の列幅単位に近い表示幅です。全角は半角の約2倍です。
func textDisplayWidth(s string) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r <= unicode.MaxASCII:
			w += 1
		default:
			w += 2
		}
	}
	return w
}

func cellName(col, row int) string {
	name, err := excelize.CoordinatesToCellName(col, row)
	if err != nil {
		return "A1"
	}
	return name
}
