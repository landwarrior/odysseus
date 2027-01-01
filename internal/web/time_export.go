package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"odysseus/internal/export"
	"odysseus/internal/store"
)

// handleTimeExport は表示日が含まれる月の実績を Excel（サマリ／詳細）で返します。
// 使えるのは管理者と本人だけです。責任者の代行閲覧では出せません。
func (s *Server) handleTimeExport(w http.ResponseWriter, r *http.Request) {
	me := personFrom(r)
	date, msg := normalizeDate(s.locale(r), r.URL.Query().Get("date"), true)
	if msg != "" {
		date = time.Now().Format("2006-01-02")
	}
	personID := r.URL.Query().Get("person")
	if personID == "" {
		personID = me.ID
	}
	if !canExportActual(me, personID) {
		s.auditEvent(r, "deny", "time_export", personID, "", "")
		http.Error(w, s.T(r, "export.forbidden"), http.StatusForbidden)
		return
	}
	person, err := s.store.GetPerson(r.Context(), personID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "export.person_not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}

	yearMonth := date[:7]
	days, err := export.MonthDays(yearMonth)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	monthStart := days[0]
	start, err := time.ParseInLocation("2006-01-02", monthStart, time.Local)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	monthUntil := start.AddDate(0, 1, 0).Format("2006-01-02")

	entries, err := s.store.ListPersonActualEntries(r.Context(), personID, monthStart, monthUntil)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	holidays, err := s.store.ListHolidayDates(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	data := export.BuildActualMonth(person.Code, person.FullName(), yearMonth, days, entries)

	var buf bytes.Buffer
	loc := s.locale(r)
	labels := export.Labels{
		SummarySheet: loc.T("export.summary_sheet"),
		DetailSheet:  loc.T("export.detail_sheet"),
		Meta:         loc.T("export.meta", "code", person.Code, "name", person.FullName(), "month", yearMonth),
		ProjectCode:  loc.T("export.project_code"),
		ProjectName:  loc.T("export.project_name"),
		Process:      loc.T("export.process"),
		Task:         loc.T("export.task"),
		Total:        loc.T("export.total"),
		Unclassified: loc.T("time.unclassified"),
	}
	if err := export.WriteActualMonthXLSX(&buf, data, holidays, labels); err != nil {
		s.fail(w, r, err)
		return
	}

	filename := loc.T("export.filename", "code", person.Code, "month", yearMonth)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`,
			asciiFilename(person.Code, yearMonth), url.PathEscape(filename)))
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	_, _ = w.Write(buf.Bytes())
	s.auditEvent(r, "ok", "time_export", person.ID, person.Code, yearMonth)
}

// canExportActual は実績 Excel を権限上出せるとき真です（管理者、または本人分）。
func canExportActual(me *store.Person, personID string) bool {
	return me != nil && (me.IsAdmin || me.ID == personID)
}

// canShowActualExport は権限があり、表示日の月に実績が1件以上あるとき真です。
// knownHasActuals が真なら、完了前案件の画面データですでに実績ありと分かっているので DB を問いません。
func (s *Server) canShowActualExport(ctx context.Context, me *store.Person, personID, date string, knownHasActuals bool) (bool, error) {
	if !canExportActual(me, personID) {
		return false, nil
	}
	if knownHasActuals {
		return true, nil
	}
	if len(date) < 7 {
		return false, nil
	}
	monthStart := date[:7] + "-01"
	start, err := time.ParseInLocation("2006-01-02", monthStart, time.Local)
	if err != nil {
		return false, err
	}
	monthUntil := start.AddDate(0, 1, 0).Format("2006-01-02")
	return s.store.HasPersonActualEntries(ctx, personID, monthStart, monthUntil)
}

func asciiFilename(code, yearMonth string) string {
	return fmt.Sprintf("actual_%s_%s.xlsx", code, yearMonth)
}
