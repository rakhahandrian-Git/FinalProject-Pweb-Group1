package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
)

// MeJSON represents the currently authenticated user.
type MeJSON struct {
	ID        int    `json:"id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	CSRFToken string `json:"csrf_token"`
}

// APICourt represents court information returned by the API.
type APICourt struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	PricePerHour string `json:"price_per_hour"`
	IsActive     bool   `json:"is_active"`
}

// APIBooking represents booking information returned by the API.
type APIBooking struct {
	ID          int    `json:"id"`
	UserID      int    `json:"user_id"`
	Username    string `json:"username"`
	CourtID     int    `json:"court_id"`
	CourtName   string `json:"court_name"`
	BookingDate string `json:"booking_date"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
	TotalPrice  string `json:"total_price"`
	Status      string `json:"status"`
}

// ---------- JSON helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Println("Failed to encode JSON response:", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// readJSON decodes the request body into dst.
// Unknown fields are rejected.
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError

		if errors.As(err, &tooBig) {
			writeError(
				w,
				http.StatusRequestEntityTooLarge,
				"Request body is too large.",
			)
			return false
		}

		writeError(
			w,
			http.StatusBadRequest,
			"Invalid JSON: "+err.Error(),
		)
		return false
	}

	return true
}

// pathID reads the {id} part of the URL.
func pathID(r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	return id, err == nil && id > 0
}

// ---------- API Authentication Guards ----------

// apiRequireLogin protects API endpoints that require authentication.
func apiRequireLogin(next protectedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := currentSession(r)

		if !ok {
			writeError(
				w,
				http.StatusUnauthorized,
				"Login required.",
			)
			return
		}

		if !csrfOK(r, s) {
			writeError(
				w,
				http.StatusForbidden,
				"Invalid or missing CSRF token.",
			)
			return
		}

		next(w, r, s)
	}
}

// apiRequireAdmin protects API endpoints that require administrator access.
func apiRequireAdmin(next protectedHandler) http.HandlerFunc {
	return apiRequireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		if !s.IsAdmin() {
			writeError(
				w,
				http.StatusForbidden,
				"Admins only.",
			)
			return
		}

		next(w, r, s)
	})
}

// ---------- Login ----------

// apiLoginHandler authenticates a user through JSON.
func apiLoginHandler(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)

	if wait := loginLimiter.blocked(ip); wait > 0 {
		w.Header().Set(
			"Retry-After",
			strconv.Itoa(int(wait.Seconds())+1),
		)

		writeError(
			w,
			http.StatusTooManyRequests,
			"Too many failed attempts. Try again later.",
		)
		return
	}

	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if !readJSON(w, r, &in) {
		return
	}

	s, ok, err := authenticate(in.Username, in.Password)

	if err != nil {
		log.Println(err)
		writeError(
			w,
			http.StatusInternalServerError,
			"Server error.",
		)
		return
	}

	if !ok {
		loginLimiter.fail(ip)

		writeError(
			w,
			http.StatusUnauthorized,
			"Incorrect username or password.",
		)
		return
	}

	loginLimiter.reset(ip)

	s = startSession(w, s)

	writeJSON(w, http.StatusOK, meOf(s))
}

// meOf converts a session into a JSON user response.
func meOf(s Session) MeJSON {
	return MeJSON{
		ID:        s.UserID,
		Username:  s.Username,
		Role:      s.Role,
		CSRFToken: s.CSRF,
	}
}

// apiMeHandler returns the currently authenticated user.
func apiMeHandler(w http.ResponseWriter, r *http.Request, s Session) {
	writeJSON(w, http.StatusOK, meOf(s))
}

// apiLogoutHandler ends the current API session.
func apiLogoutHandler(w http.ResponseWriter, r *http.Request, s Session) {
	endSession(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Court API ----------

// apiCourtsHandler returns the list of courts.
//
// Players can see active courts only.
// Administrators can see all courts.
func apiCourtsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	query := `
		SELECT
			id,
			name,
			type,
			CAST(price_per_hour AS CHAR),
			is_active
		FROM courts
	`

	// Players cannot see inactive courts.
	if !s.IsAdmin() {
		query += ` WHERE is_active = TRUE`
	}

	query += ` ORDER BY id`

	rows, err := db.Query(query)
	if err != nil {
		log.Println("Failed to retrieve courts for API:", err)

		writeError(
			w,
			http.StatusInternalServerError,
			"Could not retrieve courts.",
		)
		return
	}
	defer rows.Close()

	courts := []APICourt{}

	for rows.Next() {
		var court APICourt

		if err := rows.Scan(
			&court.ID,
			&court.Name,
			&court.Type,
			&court.PricePerHour,
			&court.IsActive,
		); err != nil {
			log.Println("Failed to scan court for API:", err)

			writeError(
				w,
				http.StatusInternalServerError,
				"Could not read court data.",
			)
			return
		}

		courts = append(courts, court)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading courts for API:", err)

		writeError(
			w,
			http.StatusInternalServerError,
			"Could not read court data.",
		)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"courts": courts,
		},
	)
}

// ---------- Booking API ----------

// apiBookingsHandler returns booking information.
//
// Players can see their own bookings only.
// Administrators can see all customer bookings.
func apiBookingsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	query := `
		SELECT
			b.id,
			b.user_id,
			u.username,
			b.court_id,
			c.name,
			DATE_FORMAT(b.booking_date, '%Y-%m-%d'),
			TIME_FORMAT(b.start_time, '%H:%i:%s'),
			TIME_FORMAT(b.end_time, '%H:%i:%s'),
			CAST(b.total_price AS CHAR),
			b.status
		FROM bookings b
		JOIN users u ON u.id = b.user_id
		JOIN courts c ON c.id = b.court_id
	`

	var args []any

	// Players can only retrieve their own bookings.
	if !s.IsAdmin() {
		query += ` WHERE b.user_id = ?`
		args = append(args, s.UserID)
	}

	query += `
		ORDER BY b.booking_date DESC, b.start_time DESC
	`

	rows, err := db.Query(query, args...)
	if err != nil {
		log.Println("Failed to retrieve bookings for API:", err)

		writeError(
			w,
			http.StatusInternalServerError,
			"Could not retrieve bookings.",
		)
		return
	}
	defer rows.Close()

	bookings := []APIBooking{}

	for rows.Next() {
		var booking APIBooking

		if err := rows.Scan(
			&booking.ID,
			&booking.UserID,
			&booking.Username,
			&booking.CourtID,
			&booking.CourtName,
			&booking.BookingDate,
			&booking.StartTime,
			&booking.EndTime,
			&booking.TotalPrice,
			&booking.Status,
		); err != nil {
			log.Println("Failed to scan booking for API:", err)

			writeError(
				w,
				http.StatusInternalServerError,
				"Could not read booking data.",
			)
			return
		}

		bookings = append(bookings, booking)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading bookings for API:", err)

		writeError(
			w,
			http.StatusInternalServerError,
			"Could not read booking data.",
		)
		return
	}

	writeJSON(
		w,
		http.StatusOK,
		map[string]any{
			"bookings": bookings,
		},
	)
}
