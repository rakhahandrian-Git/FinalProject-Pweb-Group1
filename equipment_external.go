package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const equipmentBaseCurrency = "EUR"

// externalAPIClient enforces a short timeout so external outages never hang server handlers.
var externalAPIClient = &http.Client{
	Timeout: 5 * time.Second,
}

type frankfurterResponse struct {
	Base  string             `json:"base"`
	Rates map[string]float64 `json:"rates"`
}

// PublicHoliday represents a holiday entry returned by the Nager.Date API.
type PublicHoliday struct {
	Date      string `json:"date"`
	LocalName string `json:"localName"`
	Name      string `json:"name"`
}

func isAllowedCurrency(code string) bool {
	switch code {
	case "EUR", "IDR", "USD":
		return true
	default:
		return false
	}
}

func isAllowedHolidayCountry(code string) bool {
	switch code {
	case "ID", "FR", "ES", "US":
		return true
	default:
		return false
	}
}

func roundCents(v float64) float64 {
	return math.Round(v*100) / 100
}

// fetchExchangeRate queries Frankfurter API for the latest rate between two allowlisted currencies.
func fetchExchangeRate(from, to string) (float64, error) {
	if !isAllowedCurrency(from) || !isAllowedCurrency(to) {
		return 0, fmt.Errorf("unsupported currency")
	}
	if from == to {
		return 1, nil
	}

	url := fmt.Sprintf("https://api.frankfurter.dev/v1/latest?base=%s&symbols=%s", from, to)
	resp, err := externalAPIClient.Get(url)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("exchange rate API returned status %d", resp.StatusCode)
	}

	var data frankfurterResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&data); err != nil {
		return 0, err
	}

	rate, ok := data.Rates[to]
	if !ok || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, fmt.Errorf("invalid exchange rate")
	}

	return rate, nil
}

// fetchPublicHolidays queries Nager.Date API for public holidays in an allowlisted country and year.
func fetchPublicHolidays(year int, country string) ([]PublicHoliday, error) {
	if year < 2020 || year > 2035 {
		return nil, fmt.Errorf("year out of range")
	}
	if !isAllowedHolidayCountry(country) {
		return nil, fmt.Errorf("unsupported country code")
	}

	url := fmt.Sprintf("https://date.nager.at/api/v3/PublicHolidays/%d/%s", year, country)
	resp, err := externalAPIClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("holiday API returned status %d", resp.StatusCode)
	}

	var holidays []PublicHoliday
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&holidays); err != nil {
		return nil, err
	}

	return holidays, nil
}

// upcomingHolidays filters public holidays from today forward (up to limit items).
func upcomingHolidays(holidays []PublicHoliday, today time.Time, limit int) []PublicHoliday {
	todayStr := today.Format("2006-01-02")
	var out []PublicHoliday
	for _, h := range holidays {
		if h.Date >= todayStr {
			out = append(out, h)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

// holidaysInDateRange returns holiday descriptions falling between startDate and endDate (YYYY-MM-DD).
func holidaysInDateRange(holidays []PublicHoliday, startDate, endDate string) []PublicHoliday {
	var matched []PublicHoliday
	for _, h := range holidays {
		if h.Date >= startDate && h.Date <= endDate {
			matched = append(matched, h)
		}
	}
	return matched
}

// formatEquipmentMoney formats an amount in EUR, USD, or IDR for display in templates.
func formatEquipmentMoney(amount float64, currency string) string {
	switch currency {
	case "IDR":
		rounded := math.Round(amount)
		neg := rounded < 0
		if neg {
			rounded = -rounded
		}
		raw := fmt.Sprintf("%.0f", rounded)
		var parts []string
		for len(raw) > 3 {
			parts = append([]string{raw[len(raw)-3:]}, parts...)
			raw = raw[:len(raw)-3]
		}
		parts = append([]string{raw}, parts...)
		formatted := "Rp " + strings.Join(parts, ".")
		if neg {
			return "-" + formatted
		}
		return formatted
	case "USD":
		return fmt.Sprintf("$%.2f", amount)
	default:
		return fmt.Sprintf("€%.2f", amount)
	}
}
