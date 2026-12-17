package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
)

const baseCurrency = "EUR"

type ExchangeRateResponse struct {
	Base  string             `json:"base"`
	Rates map[string]float64 `json:"rates"`
}

func convertCurrency(amount float64, from string, to string) (float64, error) {
	allowedCurrencies := map[string]bool{
		"EUR": true,
		"IDR": true,
		"USD": true,
	}

	if !allowedCurrencies[from] || !allowedCurrencies[to] {
		return 0, fmt.Errorf("unsupported currency")
	}

	if amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, fmt.Errorf("invalid amount")
	}

	if from == to {
		return amount, nil
	}

	url := fmt.Sprintf(
		"https://api.frankfurter.dev/v1/latest?base=%s&symbols=%s",
		from, to,
	)

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("exchange rate API unavailable")
	}

	var data ExchangeRateResponse

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return 0, err
	}

	rate, ok := data.Rates[to]

	if !ok || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, fmt.Errorf("invalid exchange rate")
	}

	return amount * rate, nil
}

func formatIDR(amount float64) string {
	value := fmt.Sprintf("%.0f", amount)

	var parts []string

	for len(value) > 3 {
		parts = append([]string{value[len(value)-3:]}, parts...)
		value = value[:len(value)-3]
	}

	parts = append([]string{value}, parts...)

	return strings.Join(parts, ".")
}