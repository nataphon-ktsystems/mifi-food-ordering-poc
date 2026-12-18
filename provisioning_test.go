package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFinishProvisioning(t *testing.T) {
	app := App{
		db:        Database{Provisioning: true, ProvisionSlipPending: true, QRPending: true, Items: []Item{{Name: "test"}}, Orders: []Order{{ID: 1}}},
		path:      filepath.Join(t.TempDir(), "orders.json"),
		sessions:  map[string]time.Time{"session": time.Now().Add(time.Hour)},
		wifiSSID:  "Foodshop-test",
		wifiKey:   "test-password",
		publicURL: "https://example.test/",
	}
	form := url.Values{"token": {"session"}}
	post := func() int {
		request := httptest.NewRequest(http.MethodPost, "/admin/finish-provisioning", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(&http.Cookie{Name: "shop_session", Value: "session"})
		response := httptest.NewRecorder()
		app.serve(response, request)
		return response.Code
	}
	if got := post(); got != 400 || len(app.db.Orders) != 1 {
		t.Fatalf("unchecked QC returned %d or lost test data", got)
	}
	for _, check := range checksFor(true, false) {
		form.Set(check, "on")
	}
	app.printInFlight = true
	if got := post(); got != 409 {
		t.Fatalf("finish during print returned %d", got)
	}
	app.printInFlight = false
	if got := post(); got != 303 {
		t.Fatalf("finish returned %d", got)
	}
	if app.db.Provisioning || app.db.ProvisionSlipPending || app.db.QRPending || app.db.QCPassed == "" ||
		len(app.db.Items) != 0 || len(app.db.Orders) != 0 || len(app.sessions) != 0 {
		t.Fatal("finish did not clear test data and sessions and record QC")
	}
	if app.wifiSSID != "Foodshop-test" || app.wifiKey != "test-password" || app.publicURL != "https://example.test/" {
		t.Fatal("finish modified the device identity")
	}
}
