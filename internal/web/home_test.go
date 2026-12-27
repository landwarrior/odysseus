package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"odysseus/internal/report"
	"odysseus/internal/store"
)

// TestHomeNotesOnlyWhenNeeded は、ホームの注記が、該当する案件があるものだけ出ることを確かめます。
func TestHomeNotesOnlyWhenNeeded(t *testing.T) {
	srv, _ := newSessionTestApp(t)
	known := homeRow{Project: store.Project{ID: "p1", Code: "P1", Name: "案件"}, Report: report.Report{ActualKnown: true}}
	unset := known
	unset.Report.ActualKnown = false
	over := known
	over.OverBudget = true

	cases := []struct {
		name       string
		rows       []homeRow
		unset, red bool
	}{
		{"none", []homeRow{known}, false, false},
		{"unset", []homeRow{known, unset}, true, false},
		{"over", []homeRow{over}, false, true},
		{"both", []homeRow{unset, over}, true, true},
	}
	for _, c := range cases {
		page := homePage{base: base{Lang: "ja", Me: &store.Person{IsAdmin: true}}}
		for _, row := range c.rows {
			page.addRow(row)
		}
		rec := httptest.NewRecorder()
		srv.render(rec, http.StatusOK, "home", page)
		body := rec.Body.String()
		if got := strings.Contains(body, "「※」が付いた案件は"); got != c.unset {
			t.Errorf("%s: unset note shown = %v", c.name, got)
		}
		if got := strings.Contains(body, "赤いカードの案件は"); got != c.red {
			t.Errorf("%s: over note shown = %v", c.name, got)
		}
		if got := strings.Contains(body, " ※"); got != c.unset {
			t.Errorf("%s: ※ mark shown = %v", c.name, got)
		}
	}
}
