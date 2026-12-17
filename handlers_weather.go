package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"time"
)

// Approximate coordinates for Surabaya, East Java, Indonesia.
const (
	weatherLatitude  = -7.249170
	weatherLongitude = 112.750830
	weatherLocation  = "Surabaya, East Java, Indonesia"
)

// WeatherForecastDay represents one day of weather information.
type WeatherForecastDay struct {
	Date            string
	Description     string
	MinTemperature  float64
	MaxTemperature  float64
	RainProbability int
}

// WeatherPage contains the information displayed
// on the outdoor court weather page.
type WeatherPage struct {
	User         Session
	Court        CourtRow
	Location     string
	Forecasts    []WeatherForecastDay
	ErrorMessage string
}

// OpenMeteoResponse represents the JSON response
// returned by the Open-Meteo API.
type OpenMeteoResponse struct {
	Daily struct {
		Time                     []string  `json:"time"`
		WeatherCode              []int     `json:"weather_code"`
		Temperature2mMax         []float64 `json:"temperature_2m_max"`
		Temperature2mMin         []float64 `json:"temperature_2m_min"`
		PrecipitationProbability []float64 `json:"precipitation_probability_max"`
	} `json:"daily"`
}

// courtWeatherHandler displays the weather forecast
// for an active outdoor court.
func courtWeatherHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Get the court ID from the URL.
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Retrieve the selected active court.
	var court CourtRow

	err := db.QueryRow(
		`SELECT id, name, type, price_per_hour, is_active
		FROM courts
		WHERE id = ? AND is_active = TRUE`,
		id,
	).Scan(
		&court.ID,
		&court.Name,
		&court.Type,
		&court.PricePerHour,
		&court.IsActive,
	)

	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}

	if err != nil {
		log.Println("Failed to retrieve court for weather:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Weather forecasts are only available for outdoor courts.
	if court.Type != "outdoor" {
		http.NotFound(w, r)
		return
	}

	page := WeatherPage{
		User:     s,
		Court:    court,
		Location: weatherLocation,
	}

	// Fetch weather data with a 10-second timeout.
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	forecasts, err := fetchOpenMeteoForecast(ctx)
	if err != nil {
		log.Println("Failed to fetch Open-Meteo forecast:", err)

		page.ErrorMessage = "Weather forecast is temporarily unavailable. Please try again later."
	} else {
		page.Forecasts = forecasts
	}

	// Render the weather page.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tpl.ExecuteTemplate(w, "weather.html", page); err != nil {
		log.Println("Failed to render weather page:", err)
	}
}

// fetchOpenMeteoForecast retrieves a five-day forecast
// from the Open-Meteo Forecast API.
func fetchOpenMeteoForecast(ctx context.Context) ([]WeatherForecastDay, error) {
	// Prepare API query parameters.
	params := url.Values{}

	params.Set("latitude", fmt.Sprintf("%f", weatherLatitude))
	params.Set("longitude", fmt.Sprintf("%f", weatherLongitude))

	params.Set(
		"daily",
		"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max",
	)

	params.Set("forecast_days", "5")
	params.Set("timezone", "auto")

	apiURL := "https://api.open-meteo.com/v1/forecast?" + params.Encode()

	// Create the HTTP request.
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		apiURL,
		nil,
	)

	if err != nil {
		return nil, fmt.Errorf("failed to create weather request: %w", err)
	}

	// Send the request.
	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to contact Open-Meteo: %w", err)
	}
	defer resp.Body.Close()

	// Check the API response status.
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"Open-Meteo returned status %s",
			resp.Status,
		)
	}

	// Read the JSON response.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("failed to read weather response: %w", err)
	}

	var result OpenMeteoResponse

	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to decode weather response: %w", err)
	}

	// Check whether the API returned forecast data.
	days := len(result.Daily.Time)

	if days == 0 ||
		len(result.Daily.WeatherCode) != days ||
		len(result.Daily.Temperature2mMax) != days ||
		len(result.Daily.Temperature2mMin) != days ||
		len(result.Daily.PrecipitationProbability) != days {
		return nil, fmt.Errorf("incomplete weather forecast data")
	}

	// Convert API data into application data.
	forecasts := make([]WeatherForecastDay, 0, days)

	for i := 0; i < days; i++ {
		forecast := WeatherForecastDay{
			Date:            result.Daily.Time[i],
			Description:     weatherDescription(result.Daily.WeatherCode[i]),
			MaxTemperature:  result.Daily.Temperature2mMax[i],
			MinTemperature:  result.Daily.Temperature2mMin[i],
			RainProbability: int(math.Round(result.Daily.PrecipitationProbability[i])),
		}

		forecasts = append(forecasts, forecast)
	}

	return forecasts, nil
}

// weatherDescription converts a WMO weather code
// into a readable weather description.
func weatherDescription(code int) string {
	switch code {
	case 0:
		return "Clear sky"
	case 1:
		return "Mainly clear"
	case 2:
		return "Partly cloudy"
	case 3:
		return "Overcast"
	case 45, 48:
		return "Fog"
	case 51:
		return "Light drizzle"
	case 53:
		return "Moderate drizzle"
	case 55:
		return "Dense drizzle"
	case 56, 57:
		return "Freezing drizzle"
	case 61:
		return "Slight rain"
	case 63:
		return "Moderate rain"
	case 65:
		return "Heavy rain"
	case 66, 67:
		return "Freezing rain"
	case 71:
		return "Slight snowfall"
	case 73:
		return "Moderate snowfall"
	case 75:
		return "Heavy snowfall"
	case 77:
		return "Snow grains"
	case 80:
		return "Slight rain showers"
	case 81:
		return "Moderate rain showers"
	case 82:
		return "Violent rain showers"
	case 85, 86:
		return "Snow showers"
	case 95:
		return "Thunderstorm"
	case 96, 99:
		return "Thunderstorm with hail"
	default:
		return "Unknown weather condition"
	}
}
