package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// 実績登録の日付欄に曜日を出し、土曜、日曜、祝日・休業日で文字色のクラスを変える。
func TestTimePageShowsWeekday(t *testing.T) {
	app := newConsistencyApp(t)
	ctx := context.Background()
	for date, name := range map[string]string{"2026-04-29": "昭和の日", "2026-04-18": "創立記念日", "2026-04-30": ""} {
		if err := app.st.UpsertHoliday(ctx, date, name); err != nil {
			t.Fatal(err)
		}
	}
	const field = `<label class="field time-date-field`
	check := func(body, date, open, weekday string) {
		t.Helper()
		if !strings.Contains(body, field+open) || !strings.Contains(body, `<span class="time-weekday">(`+weekday+`)</span>`) {
			t.Errorf("%s: 曜日 %s か、クラス %q がありません", date, weekday, open)
		}
	}
	cases := []struct{ date, open, weekday string }{
		{"2026-04-10", `">`, "金"},
		{"2026-04-11", ` day-sat">`, "土"},
		{"2026-04-12", ` day-off">`, "日"},
		{"2026-04-18", ` day-off" title="創立記念日">`, "土"}, // 土曜の祝日は祝日の色
		{"2026-04-29", ` day-off" title="昭和の日">`, "水"},
		{"2026-04-30", ` day-off">`, "木"}, // 名称なしの休業日
	}
	// アサインが無い画面にも出る。
	check(app.admin.getBody(t, "/time?date=2026-04-11"), "アサインなし", ` day-sat">`, "土")
	_, assignmentID := app.project(t, "W1", app.memberID)
	for _, c := range cases {
		check(app.admin.getBody(t, "/time?date="+c.date+"&person="+app.memberID), c.date, c.open, c.weekday)
	}
	// 入力エラーで出し直した画面でも、入力中の日の曜日のまま。
	form := app.timeForm(t)
	form.Set("work_date", "2026-04-11")
	form.Set("minutes_"+assignmentID, "abc")
	status, body := app.post(t, "/time", form)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d", status)
	}
	check(body, "入力エラー", ` day-sat">`, "土")
}
