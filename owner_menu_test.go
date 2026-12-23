package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerMenuOrder(t *testing.T) {
	app := App{path: filepath.Join(t.TempDir(), "orders.json"), db: Database{
		MenuVersion: "new",
		TableLinks:  map[string]string{"table-token": "17"},
		Items: []Item{{Name: "ก๋วยเตี๋ยวแคะ", Satang: 6000, Active: true,
			Choices:  []Option{{Name: "เส้นปลา", Satang: 1000}},
			Soup:     []Option{{Name: "โฟน้ำ"}},
			Extras:   []Option{{Name: "พิเศษ", Satang: 1000}, {Name: "เพิ่มหมึก,เห็ด,เลือด", Satang: 3000}},
			ExtraMax: 2}},
	}}
	form := url.Values{"q0": {"1"}, "c0": {"0"}, "s0": {"0"}, "e0": {"0", "1"}}
	submit := func() int {
		req := httptest.NewRequest(http.MethodPost, "/order?table_qr=table-token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		result := httptest.NewRecorder()
		app.serve(result, req)
		return result.Code
	}
	if got := submit(); got != http.StatusConflict {
		t.Fatalf("stale form status=%d", got)
	}
	form.Set("menu_version", "new")
	if got := submit(); got != http.StatusSeeOther {
		t.Fatalf("order status=%d", got)
	}
	line := app.db.Orders[0].Lines[0]
	if line.Satang != 11000 || len(line.Options) != 4 || app.db.Orders[0].Table != "17" {
		t.Fatalf("unexpected order: %+v", app.db.Orders[0])
	}
}
