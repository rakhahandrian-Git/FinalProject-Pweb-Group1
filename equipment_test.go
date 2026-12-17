package main

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidateEquipmentInput(t *testing.T) {
	tests := []struct {
		name    string
		eqName  string
		desc    string
		stock   int
		price   float64
		wantErr bool
	}{
		{"valid item", "Padel Racket Pro", "Carbon fiber frame", 15, 7.50, false},
		{"empty name", "", "Desc", 5, 5.00, true},
		{"too long name", strings.Repeat("a", 101), "Desc", 5, 5.00, true},
		{"negative stock", "Racket", "Desc", -1, 5.00, true},
		{"zero price", "Racket", "Desc", 5, 0, true},
		{"nan price", "Racket", "Desc", 5, math.NaN(), true},
		{"inf price", "Racket", "Desc", 5, math.Inf(1), true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			msg := validateEquipmentInput(tc.eqName, tc.desc, tc.stock, tc.price)
			if (msg != "") != tc.wantErr {
				t.Fatalf("got msg=%q, wantErr=%v", msg, tc.wantErr)
			}
		})
	}
}

func TestValidateRentalDatesAndTotal(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	_, _, days, msg := validateRentalDates("2026-12-16", "2026-12-16", now)
	if msg != "" || days != 1 {
		t.Fatalf("same-day rental: got days=%d msg=%q", days, msg)
	}

	_, _, days, msg = validateRentalDates("2026-12-17", "2026-12-19", now)
	if msg != "" || days != 3 {
		t.Fatalf("3-day rental: got days=%d msg=%q", days, msg)
	}

	if total := calculateRentalTotal(5.55, 2, 3); total != 33.30 {
		t.Fatalf("calculateRentalTotal got %.2f, want 33.30", total)
	}

	if _, _, _, msg = validateRentalDates("2026-12-15", "2026-12-16", now); msg == "" {
		t.Fatal("expected error for past rental date")
	}

	if _, _, _, msg = validateRentalDates("2026-12-18", "2026-12-17", now); msg == "" {
		t.Fatal("expected error when due_date is before rental_date")
	}

	if _, _, _, msg = validateRentalDates("2026-12-16", "2027-04-01", now); msg == "" {
		t.Fatal("expected error for duration exceeding 90 days")
	}
}

func TestExternalAPIAllowlistsAndFormatting(t *testing.T) {
	if !isAllowedCurrency("EUR") || !isAllowedCurrency("IDR") || !isAllowedCurrency("USD") {
		t.Fatal("expected EUR, IDR, USD to be allowed")
	}
	if isAllowedCurrency("BTC") || isAllowedCurrency("EUR&evil=1") {
		t.Fatal("expected arbitrary currency to be rejected")
	}

	if !isAllowedHolidayCountry("ID") || !isAllowedHolidayCountry("FR") {
		t.Fatal("expected ID and FR to be allowed")
	}
	if isAllowedHolidayCountry("../../etc") {
		t.Fatal("expected invalid country code to be rejected")
	}

	if got := formatEquipmentMoney(12.5, "EUR"); got != "€12.50" {
		t.Fatalf("EUR formatting got %q", got)
	}
	if got := formatEquipmentMoney(12.5, "USD"); got != "$12.50" {
		t.Fatalf("USD formatting got %q", got)
	}
	if got := formatEquipmentMoney(85000, "IDR"); got != "Rp 85.000" {
		t.Fatalf("IDR formatting got %q", got)
	}
}

func TestHolidayFiltering(t *testing.T) {
	holidays := []PublicHoliday{
		{Date: "2026-01-01", Name: "New Year"},
		{Date: "2026-12-25", Name: "Christmas Day"},
		{Date: "2026-12-31", Name: "New Year's Eve"},
	}
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	upcoming := upcomingHolidays(holidays, today, 5)
	if len(upcoming) != 2 || upcoming[0].Date != "2026-12-25" {
		t.Fatalf("unexpected upcoming holidays: %+v", upcoming)
	}

	matched := holidaysInDateRange(holidays, "2026-12-24", "2026-12-26")
	if len(matched) != 1 || matched[0].Name != "Christmas Day" {
		t.Fatalf("unexpected matched holidays: %+v", matched)
	}
}

func TestAPISecurityGuards(t *testing.T) {
	called := false
	protected := apiRequireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		called = true
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	})

	// 1. Unauthenticated request must return 401
	req := httptest.NewRequest(http.MethodGet, "/api/equipment", nil)
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || called {
		t.Fatalf("expected 401 and handler not called, got %d", rec.Code)
	}

	// 2. Authenticated POST without CSRF token must return 403
	token := "test-session-token"
	sessionsMu.Lock()
	sessions[token] = Session{
		UserID:   2,
		Username: "player1",
		Role:     "player",
		CSRF:     "expected-csrf",
		Expires:  time.Now().Add(time.Minute),
	}
	sessionsMu.Unlock()
	defer func() {
		sessionsMu.Lock()
		delete(sessions, token)
		sessionsMu.Unlock()
	}()

	postReq := httptest.NewRequest(http.MethodPost, "/api/rentals", strings.NewReader(`{}`))
	postReq.AddCookie(&http.Cookie{Name: cookieName, Value: token})
	postRec := httptest.NewRecorder()
	protected.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF token, got %d", postRec.Code)
	}

	// 3. Player calling admin-only endpoint with valid CSRF must return 403
	adminOnly := apiRequireAdmin(func(w http.ResponseWriter, r *http.Request, s Session) {
		w.WriteHeader(http.StatusOK)
	})
	adminReq := httptest.NewRequest(http.MethodPost, "/api/equipment", strings.NewReader(`{}`))
	adminReq.AddCookie(&http.Cookie{Name: cookieName, Value: token})
	adminReq.Header.Set("X-CSRF-Token", "expected-csrf")
	adminRec := httptest.NewRecorder()
	adminOnly.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin user, got %d", adminRec.Code)
	}

	// 4. Unknown JSON fields must be rejected
	var dst struct {
		Name string `json:"name"`
	}
	badJSONReq := httptest.NewRequest(http.MethodPost, "/api/equipment", strings.NewReader(`{"name":"Racket","unknown_field":123}`))
	badJSONRec := httptest.NewRecorder()
	if readJSON(badJSONRec, badJSONReq, &dst) {
		t.Fatal("expected readJSON to reject unknown fields")
	}
	if badJSONRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unknown JSON field, got %d", badJSONRec.Code)
	}
}
