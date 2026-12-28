package export

import (
	"bytes"
	"testing"

	"odysseus/internal/store"

	"github.com/xuri/excelize/v2"
)

func TestMonthDays(t *testing.T) {
	days, err := MonthDays("2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 30 || days[0] != "2026-04-01" || days[29] != "2026-04-30" {
		t.Fatalf("days = %+v", days)
	}
}

func TestBuildAndWriteActualMonth(t *testing.T) {
	days, err := MonthDays("2026-04")
	if err != nil {
		t.Fatal(err)
	}
	entries := []store.ActualEntry{
		{ProjectID: "p1", ProjectCode: "P1", ProjectName: "案件A", ProcessName: "製造", TaskID: "t1", TaskName: "画面", WorkDate: "2026-04-01", Minutes: 240},
		{ProjectID: "p1", ProjectCode: "P1", ProjectName: "案件A", ProcessName: "製造", TaskID: "t2", TaskName: "API", WorkDate: "2026-04-02", Minutes: 480},
		{ProjectID: "p2", ProjectCode: "P2", ProjectName: "案件B", ProcessName: "設計", TaskID: "", TaskName: "", WorkDate: "2026-04-01", Minutes: 120},
		{ProjectID: "p1", ProjectCode: "P1", ProjectName: "案件A", ProcessName: "製造", TaskID: "t1", TaskName: "画面", WorkDate: "2026-04-01", Minutes: 60},
	}
	data := BuildActualMonth("m01", "山田", "2026-04", days, entries)
	if len(data.Summary) != 2 {
		t.Fatalf("summary rows = %d", len(data.Summary))
	}
	if data.Summary[0].ProjectCode != "P1" {
		t.Fatalf("summary[0] = %+v", data.Summary[0])
	}
	if data.Summary[0].Minutes[0] != 300 { // 240+60
		t.Fatalf("P1 Apr1 = %d", data.Summary[0].Minutes[0])
	}
	if data.Summary[0].Minutes[1] != 480 {
		t.Fatalf("P1 Apr2 = %d", data.Summary[0].Minutes[1])
	}
	if len(data.Detail) != 3 {
		t.Fatalf("detail rows = %d", len(data.Detail))
	}

	var buf bytes.Buffer
	// 2026-04-03 は金曜。祝日マスタにあれば赤になる。
	if err := WriteActualMonthXLSX(&buf, data, []string{"2026-04-03"}, testLabels); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) != 2 || sheets[0] != "サマリ" || sheets[1] != "詳細" {
		t.Fatalf("sheets = %+v", sheets)
	}
	v, err := f.GetCellValue("サマリ", "C4")
	if err != nil {
		t.Fatal(err)
	}
	if v != "5" { // 300分 = 5時間
		t.Fatalf("summary C4 = %q", v)
	}
	task, err := f.GetCellValue("詳細", "D4")
	if err != nil {
		t.Fatal(err)
	}
	if task != "画面" && task != "API" && task != "（未分類）" {
		t.Fatalf("detail task = %q", task)
	}
	firstDay, err := f.GetCellValue("サマリ", "C3")
	if err != nil {
		t.Fatal(err)
	}
	if firstDay != "4/1" {
		t.Fatalf("first day header = %q", firstDay)
	}
	// 横軸は月末まで（合計列の直前が 4/30）
	lastDay, err := f.GetCellValue("サマリ", "AF3")
	if err != nil {
		t.Fatal(err)
	}
	if lastDay != "4/30" {
		t.Fatalf("last day header = %q", lastDay)
	}
	styleID, err := f.GetCellStyle("サマリ", "C4")
	if err != nil {
		t.Fatal(err)
	}
	if styleID != 0 {
		t.Fatalf("hours cell style = %d, want 0 (標準)", styleID)
	}
	weekdayStyle, err := f.GetCellStyle("サマリ", "C3") // 2026-04-01 は水曜・祝日なし
	if err != nil {
		t.Fatal(err)
	}
	if weekdayStyle != 0 {
		t.Fatalf("weekday header style = %d, want 0 (標準)", weekdayStyle)
	}
	holidayStyle, err := f.GetCellStyle("サマリ", "E3") // 2026-04-03 は金曜だが祝日マスタあり
	if err != nil {
		t.Fatal(err)
	}
	if holidayStyle == 0 {
		t.Fatal("holiday header should use red style")
	}
	weekendStyle, err := f.GetCellStyle("サマリ", "F3") // 2026-04-04 は土曜
	if err != nil {
		t.Fatal(err)
	}
	if weekendStyle == 0 {
		t.Fatal("weekend header should use red style")
	}
	style, err := f.GetStyle(holidayStyle)
	if err != nil || style == nil || style.Font == nil || style.Font.Color != "FF0000" {
		t.Fatalf("holiday font = %+v err=%v", style, err)
	}
	font, err := f.GetDefaultFont()
	if err != nil {
		t.Fatal(err)
	}
	if font != "BIZ UDゴシック" {
		t.Fatalf("default font = %q", font)
	}
	summaryProps, err := f.GetSheetProps("サマリ")
	if err != nil {
		t.Fatal(err)
	}
	detailProps, err := f.GetSheetProps("詳細")
	if err != nil {
		t.Fatal(err)
	}
	if summaryProps.DefaultRowHeight == nil || detailProps.DefaultRowHeight == nil {
		t.Fatalf("default row height summary=%v detail=%v", summaryProps.DefaultRowHeight, detailProps.DefaultRowHeight)
	}
	if *summaryProps.DefaultRowHeight != *detailProps.DefaultRowHeight {
		t.Fatalf("default row height summary=%v detail=%v", *summaryProps.DefaultRowHeight, *detailProps.DefaultRowHeight)
	}
	codeW, err := f.GetColWidth("サマリ", "A")
	if err != nil {
		t.Fatal(err)
	}
	nameW, err := f.GetColWidth("サマリ", "B")
	if err != nil {
		t.Fatal(err)
	}
	dayW, err := f.GetColWidth("サマリ", "C")
	if err != nil {
		t.Fatal(err)
	}
	// 見出し「案件番号」(8) / 「案件名」(6) / 「4/1」(3) より狭くならないこと。
	if codeW < 8 || nameW < 6 || dayW < 3 {
		t.Fatalf("col widths A=%v B=%v C=%v", codeW, nameW, dayW)
	}
}

// testLabels は日本語の画面と同じ見出しです。
var testLabels = Labels{
	SummarySheet: "サマリ", DetailSheet: "詳細", Meta: "人材: P1 山田 / 対象月: 2026-04 / 単位: 時間",
	ProjectCode: "案件番号", ProjectName: "案件名", Process: "工程", Task: "タスク",
	Total: "合計", Unclassified: "（未分類）",
}

// TestBuildActualMonthKeepsProcessOrder は、詳細の工程が文字コード順でなく、渡した並び（マスタの並び順）になることを確かめます。
func TestBuildActualMonthKeepsProcessOrder(t *testing.T) {
	want := []string{"要件定義", "基本設計", "製造"}
	var entries []store.ActualEntry
	for _, process := range want {
		entries = append(entries, store.ActualEntry{ProjectID: "p", ProjectCode: "P", ProcessName: process, WorkDate: "2026-04-01", Minutes: 60})
	}
	for i, row := range BuildActualMonth("", "", "2026-04", []string{"2026-04-01"}, entries).Detail {
		if row.ProcessName != want[i] {
			t.Errorf("row %d = %s, want %s", i, row.ProcessName, want[i])
		}
	}
}
