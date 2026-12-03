package web

import (
	"testing"

	"odysseus/internal/store"
)

func TestAccumulateScheduleActualsSkipsZeroRate(t *testing.T) {
	entries := []store.TimeEntry{
		{AssignmentID: "bill", TaskID: "t1", WorkDate: "2026-11-05", Minutes: 480},
		{AssignmentID: "ojt", TaskID: "t1", WorkDate: "2026-11-05", Minutes: 240},
		{AssignmentID: "bill", TaskID: "", WorkDate: "2026-11-12", Minutes: 120},
	}
	lineOf := map[string]string{"bill": "p1", "ojt": "p1"}
	billable := map[string]bool{"bill": true, "ojt": false}

	processCells, taskCells, processTotals, taskTotals := accumulateScheduleActuals(entries, lineOf, billable)

	if got := processTotals["p1"]; got != 600 {
		t.Fatalf("process total = %d, want 600 (ojt excluded)", got)
	}
	if got := processCells["p1|2026-11|1"]; got != 480 {
		t.Fatalf("early Nov process = %d, want 480", got)
	}
	if got := processCells["p1|2026-11|2"]; got != 120 {
		t.Fatalf("mid Nov process = %d, want 120", got)
	}
	if got := taskTotals["t1"]; got != 480 {
		t.Fatalf("task total = %d, want 480 (ojt excluded)", got)
	}
	if got := taskCells["t1|2026-11|1"]; got != 480 {
		t.Fatalf("early Nov task = %d, want 480", got)
	}
}

// 割当済列の実績分子は表示期間外も含めた全期間合計であること（割当合計と同じ扱い）。
func TestAccumulateScheduleActualsTotalsIgnoreDisplayWindow(t *testing.T) {
	entries := []store.TimeEntry{
		{AssignmentID: "bill", TaskID: "t1", WorkDate: "2026-01-05", Minutes: 480},  // 表示外
		{AssignmentID: "bill", TaskID: "t1", WorkDate: "2026-11-05", Minutes: 240}, // 表示内想定
		{AssignmentID: "bill", TaskID: "", WorkDate: "2026-12-20", Minutes: 120},   // 表示外
	}
	lineOf := map[string]string{"bill": "p1"}
	billable := map[string]bool{"bill": true}

	_, _, processTotals, taskTotals := accumulateScheduleActuals(entries, lineOf, billable)

	if got := processTotals["p1"]; got != 840 {
		t.Fatalf("process total = %d, want 840 (all periods)", got)
	}
	if got := taskTotals["t1"]; got != 720 {
		t.Fatalf("task total = %d, want 720 (all periods)", got)
	}
}

func TestUniqueAssigneesInDecade(t *testing.T) {
	assigns := []store.Assignment{
		{ID: "1", PersonID: "a", ProjectProcessID: "p1", StartDate: "2026-11-01", EndDate: "2026-11-30"},
		{ID: "2", PersonID: "a", ProjectProcessID: "p2", StartDate: "2026-11-01", EndDate: "2026-11-15"}, // 同一人物・別工程
		{ID: "3", PersonID: "b", ProjectProcessID: "p2", StartDate: "2026-11-01", EndDate: "2026-11-05"},
		{ID: "4", PersonID: "c", ProjectProcessID: "p1", StartDate: "2026-12-01", EndDate: "2026-12-10"}, // 別旬
		{ID: "5", PersonID: "d", ProjectProcessID: "p1", StartDate: "2026-11-01", EndDate: "2026-11-30"}, // 0 円（OJT）
	}
	billable := map[string]bool{
		"1": true, "2": true, "3": true, "4": true, "5": false,
	}
	if got := uniqueAssigneesInDecade(assigns, billable, "2026-11", 1, ""); got != 2 {
		t.Fatalf("early Nov unique = %d, want 2 (d excluded)", got)
	}
	if got := uniqueAssigneesInDecade(assigns, billable, "2026-11", 3, ""); got != 1 {
		t.Fatalf("late Nov unique = %d, want 1 (only a)", got)
	}
	if got := uniqueAssigneesInDecade(assigns, billable, "2026-12", 1, ""); got != 1 {
		t.Fatalf("Dec unique = %d, want 1", got)
	}
	if got := uniqueAssigneesInDecade(assigns, billable, "2026-11", 1, "p1"); got != 1 {
		t.Fatalf("p1 early Nov = %d, want 1 (only a; d excluded)", got)
	}
	if got := uniqueAssigneesInDecade(assigns, billable, "2026-11", 1, "p2"); got != 2 {
		t.Fatalf("p2 early Nov = %d, want 2 (a and b)", got)
	}
}

func TestCapacityLoadClass(t *testing.T) {
	if got := capacityLoadClass(0, 100); got != "" {
		t.Fatalf("empty load: %q", got)
	}
	if got := capacityLoadClass(79, 100); got != "" {
		t.Fatalf("under 80%%: %q", got)
	}
	if got := capacityLoadClass(80, 100); got != "cap-warn" {
		t.Fatalf("80%%: %q", got)
	}
	if got := capacityLoadClass(99, 100); got != "cap-warn" {
		t.Fatalf("under capacity: %q", got)
	}
	if got := capacityLoadClass(100, 100); got != "cap-over" {
		t.Fatalf("at capacity: %q", got)
	}
	if got := capacityLoadClass(10, 0); got != "cap-over" {
		t.Fatalf("zero capacity with load: %q", got)
	}
	if got := capacityLoadClass(0, 0); got != "" {
		t.Fatalf("zero both: %q", got)
	}
}
