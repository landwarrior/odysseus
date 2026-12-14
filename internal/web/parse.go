package web

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"odysseus/internal/calc"
	"odysseus/internal/i18n"
)

// formText は r のフォームから key の値を読み、前後の空白を除きます。
func formText(r *http.Request, key string) string {
	return strings.TrimSpace(r.FormValue(key))
}

// validStatus は status が planning、active、closed のどれかなら真です。
func validStatus(status string) bool {
	return status == "planning" || status == "active" || status == "closed"
}

// normalizeDate は raw を YYYY-MM-DD に整えます。スラッシュやドット区切り、月日の 0 埋めなし（2026/4/1）も受けます。
// required が真で raw が空なら、loc の言語のエラーメッセージを返します。正常時のメッセージは空です。
func normalizeDate(loc *i18n.Locale, raw string, required bool) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		if required {
			return "", loc.T("validate.date_required")
		}
		return "", ""
	}
	s = strings.NewReplacer("/", "-", ".", "-").Replace(s)
	t, err := time.Parse("2006-1-2", s)
	if err != nil {
		return "", loc.T("validate.date_format")
	}
	return t.Format("2006-01-02"), ""
}

// normalizeMonth は raw が YYYY-MM なら、その文字列と true を返します。
func normalizeMonth(raw string) (string, bool) {
	t, err := time.Parse("2006-01", strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

// dateOrder は end が start より前なら、startLabel と endLabel を使った loc の言語のエラーメッセージを返します。
// どちらかが空、または順序が正しければ空文字です。
func dateOrder(loc *i18n.Locale, start, end, startLabel, endLabel string) string {
	if start != "" && end != "" && end < start {
		return loc.T("validate.date_order", "start", startLabel, "end", endLabel)
	}
	return ""
}

// limitRunes は s が n 文字を超えていれば、label を含む loc の言語のエラーメッセージを返します。
func limitRunes(loc *i18n.Locale, s, label string, n int) string {
	if utf8.RuneCountInString(s) > n {
		return loc.T("validate.too_long", "label", label, "max", n)
	}
	return ""
}

// parseOptionalHours は raw（時間。0.1 刻み）を分にします。空なら 0 と空メッセージです。
func parseOptionalHours(loc *i18n.Locale, raw string) (int64, string) {
	minutes, err := calc.ParseHours(raw)
	if errors.Is(err, calc.ErrEmpty) {
		return 0, ""
	}
	if err != nil {
		return 0, loc.T("validate.hours_step")
	}
	return minutes, ""
}

// parseOptionalPersonDays は raw（人日。0.1 刻み）を分にします。空なら 0 と空メッセージです。
// standardMinutes は 1 人日の分数です。
func parseOptionalPersonDays(loc *i18n.Locale, raw string, standardMinutes int64) (int64, string) {
	minutes, err := calc.ParsePersonDays(raw, standardMinutes)
	if errors.Is(err, calc.ErrEmpty) {
		return 0, ""
	}
	if err != nil {
		return 0, loc.T("validate.estimate_step")
	}
	return minutes, ""
}

// parseRequiredHours は raw を、0 より大きい分にします。空や 0 はエラーです。
func parseRequiredHours(loc *i18n.Locale, raw string) (int64, string) {
	minutes, err := calc.ParseHours(raw)
	if err != nil || minutes <= 0 {
		return 0, loc.T("validate.planned_hours_required")
	}
	if minutes > 100000*60 {
		return 0, loc.T("validate.planned_hours_too_large")
	}
	return minutes, ""
}

// passwordIssue は password の長さを見ます。required が偽で空なら問題なしです。
// 短い、または bcrypt が扱える 72 バイトを超えるときは loc の言語のメッセージを返します。
func passwordIssue(loc *i18n.Locale, password string, required bool) string {
	if password == "" {
		if required {
			return loc.T("validate.password_required")
		}
		return ""
	}
	if utf8.RuneCountInString(password) < 8 {
		return loc.T("validate.password_short")
	}
	if len(password) > 72 {
		return loc.T("validate.password_long")
	}
	return ""
}

// checkbox は r のフォームで key のチェックが付いていれば真です。外していると項目自体が届きません。
func checkbox(r *http.Request, key string) bool {
	return r.FormValue(key) == "1"
}
