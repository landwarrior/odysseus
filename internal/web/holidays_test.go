package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestHolidaysJSON は、カレンダーが取る /holidays.json が登録済みの祝日を返し、登録した直後にも反映することを確かめます。
func TestHolidaysJSON(t *testing.T) {
	ts, st := newSessionTestServer(t)
	ctx := context.Background()
	if err := st.UpsertHoliday(ctx, "2027-01-01", "元日"); err != nil {
		t.Fatal(err)
	}

	// ログインしていなければ JSON は返さず、ログイン画面へ回す。
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Get(ts.URL + "/holidays.json")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("anonymous: %d %s", res.StatusCode, res.Header.Get("Location"))
	}

	admin := newClient(t, ts.URL)
	admin.submit(t, "/login", url.Values{"code": {"admin"}, "password": {"adminpass1"}})

	read := func() []holidayJSON {
		t.Helper()
		status, header, body := admin.getBytes(t, "/holidays.json")
		if status != http.StatusOK {
			t.Fatalf("GET /holidays.json -> %d\n%s", status, body)
		}
		if !strings.HasPrefix(header.Get("Content-Type"), "application/json") {
			t.Fatalf("content type: %s", header.Get("Content-Type"))
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Fatalf("cache control: %s", header.Get("Cache-Control"))
		}
		var list []holidayJSON
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatalf("decode: %v\n%s", err, body)
		}
		return list
	}

	if got := read(); len(got) != 1 || got[0] != (holidayJSON{Date: "2027-01-01", Name: "元日"}) {
		t.Fatalf("first: %+v", got)
	}

	if err := st.UpsertHoliday(ctx, "2027-01-04", "年始休業"); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 2 || got[1].Date != "2027-01-04" || got[1].Name != "年始休業" {
		t.Fatalf("after add: %+v", got)
	}
}
