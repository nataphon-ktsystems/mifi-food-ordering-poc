package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMenuOptionsAndSales(t *testing.T) {
	choices, ok := parseChoices("เส้นหมี่ | 0\nเส้นเล็ก | 0")
	if !ok {
		t.Fatal("noodle options rejected")
	}
	extras, ok := parseChoices("พิเศษ | 10.50")
	if !ok {
		t.Fatal("extra rejected")
	}
	a := App{path: filepath.Join(t.TempDir(), "orders.json"), db: Database{Items: []Item{{
		Name: "ก๋วยเตี๋ยว", Satang: 5000, Active: true, Choices: choices, Extras: extras,
	}}}}
	for _, check := range []struct{ path, label string }{
		{"/", "ส่งออเดอร์"},
		{"/?lang=en", "Place order"},
		{"/missing", "ไม่พบหน้านี้"},
	} {
		res := httptest.NewRecorder()
		a.serve(res, httptest.NewRequest(http.MethodGet, check.path, nil))
		if !strings.Contains(res.Body.String(), check.label) {
			t.Fatalf("localized label %q missing on %s", check.label, check.path)
		}
	}
	submit := func(extra string) int {
		form := url.Values{"table": {"7"}, "q0": {"2"}, "c0": {"1"}, "e0": {extra}}
		req := httptest.NewRequest(http.MethodPost, "/order", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := httptest.NewRecorder()
		a.serve(res, req)
		return res.Code
	}
	if got := submit("9"); got != http.StatusBadRequest {
		t.Fatalf("invalid extra returned %d", got)
	}
	if got := submit("0"); got != http.StatusSeeOther {
		t.Fatalf("valid order returned %d", got)
	}
	line := a.db.Orders[0].Lines[0]
	if line.Satang != 6050 || strings.Join(line.Options, ",") != "เส้นเล็ก,พิเศษ" {
		t.Fatalf("saved line has wrong price or options: %+v", line)
	}
	today, overall := sales(a.db.Orders, a.db.Orders[0].Created)
	if today != (Sales{Orders: 1, Items: 2, Satang: 12100}) || today != overall {
		t.Fatalf("wrong totals: today=%+v overall=%+v", today, overall)
	}
	tomorrow, overall := sales(a.db.Orders, a.db.Orders[0].Created.Add(24*time.Hour))
	if tomorrow.Orders != 0 || overall.Orders != 1 {
		t.Fatal("daily totals did not roll over")
	}
}

func TestMaintenanceReceiptOptionalAdminPassword(t *testing.T) {
	regular, err := maintenanceReceipt("Foodshop-MiFi", "wifi-test-password", "")
	if err != nil {
		t.Fatal(err)
	}
	operator, err := maintenanceReceipt("Foodshop-MiFi", "wifi-test-password", "admin-test-password")
	if err != nil {
		t.Fatal(err)
	}
	marker := []byte("Admin password: admin-test-password\n")
	if bytes.Contains(regular, marker) || !bytes.Contains(operator, marker) {
		t.Fatal("admin password must print only when provided")
	}
	// The bytes after the text header are the Wi-Fi QR. They must be unchanged.
	if !bytes.Equal(bytes.SplitN(regular, []byte("\n\n"), 2)[1], bytes.SplitN(operator, []byte("\n\n"), 2)[1]) {
		t.Fatal("the Wi-Fi QR must not include the admin password")
	}
}
