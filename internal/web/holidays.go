package web

import (
	"encoding/json"
	"errors"
	"net/http"

	"odysseus/internal/store"
)

// holidaysPage は祝日・休業日マスタです。
type holidaysPage struct {
	base
	Holidays []store.Holiday
}

// handleHolidays は祝日一覧を出します。
func (s *Server) handleHolidays(w http.ResponseWriter, r *http.Request) {
	holidays, err := s.store.ListHolidays(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, http.StatusOK, "holidays", holidaysPage{
		base: s.page(w, r, "holidays.title"), Holidays: holidays,
	})
}

// holidayJSON はカレンダーへ渡す祝日・休業日の 1 件です。
type holidayJSON struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

// handleHolidaysJSON は祝日・休業日の一覧を JSON で返します。日付欄のカレンダー（datepicker.js）が、画面を読み込んだあと最初に開いたときに 1 度だけ取ります。
// 日付欄は管理者以外の画面にもあるので、ログインしていれば読めます。登録した直後の画面でも反映するよう、ブラウザにはキャッシュさせません。
func (s *Server) handleHolidaysJSON(w http.ResponseWriter, r *http.Request) {
	holidays, err := s.store.ListHolidays(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]holidayJSON, len(holidays))
	for i, h := range holidays {
		out[i] = holidayJSON{Date: h.Date, Name: h.Name}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

// handleHolidayCreate は祝日を追加します。同じ日付なら名称を上書きします。
func (s *Server) handleHolidayCreate(w http.ResponseWriter, r *http.Request) {
	date, msg := normalizeDate(s.locale(r), r.FormValue("date"), true)
	if msg != "" {
		s.redirectWarn(w, r, "/holidays", msg)
		return
	}
	name := formText(r, "name")
	if m := limitRunes(s.locale(r), name, s.T(r, "holidays.name"), 64); m != "" {
		s.redirectWarn(w, r, "/holidays", m)
		return
	}
	if err := s.store.UpsertHoliday(r.Context(), date, name); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "holiday_save", date, name, "")
	s.redirect(w, r, "/holidays", s.T(r, "flash.saved"))
}

// handleHolidayUpdate はパスの日付の名称を更新します。
func (s *Server) handleHolidayUpdate(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	name := formText(r, "name")
	if m := limitRunes(s.locale(r), name, s.T(r, "holidays.name"), 64); m != "" {
		s.redirectWarn(w, r, "/holidays", m)
		return
	}
	if err := s.store.UpdateHolidayName(r.Context(), date, name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "holiday_update", date, name, "")
	s.redirect(w, r, "/holidays", s.T(r, "flash.updated"))
}

// handleHolidayDelete はパスの日付の祝日を削除します。
func (s *Server) handleHolidayDelete(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if err := s.store.DeleteHoliday(r.Context(), date); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, s.T(r, "error.not_found"), http.StatusNotFound)
			return
		}
		s.fail(w, r, err)
		return
	}
	s.auditEvent(r, "ok", "holiday_delete", date, "", "")
	s.redirect(w, r, "/holidays", s.T(r, "flash.deleted"))
}
