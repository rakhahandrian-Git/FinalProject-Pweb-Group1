package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
)

// AvailabilitySlot represents one one-hour booking slot.
type AvailabilitySlot struct {
	StartTime string
	EndTime   string
	Status    string
	Available bool
}

// AvailabilityPage contains the information displayed
// on the court availability page.
type AvailabilityPage struct {
	User         Session
	Court        CourtRow
	BookingDate  string
	Today        string
	Slots        []AvailabilitySlot
	Message      string
	BookingError bool
}

// MyBookingRow represents one booking displayed
// on the My Bookings page.
type MyBookingRow struct {
	ID          int
	CourtName   string
	CourtType   string
	BookingDate string
	StartTime   string
	EndTime     string
	TotalPrice  string
	Status      string
	CanCancel   bool
}

// MyBookingsPage contains the user's booking history.
type MyBookingsPage struct {
	User     Session
	Bookings []MyBookingRow
	Message  string
	Success  bool
}

// AdminBookingRow represents a booking displayed
// on the Admin Booking Management page.
type AdminBookingRow struct {
	ID          int
	Username    string
	CourtName   string
	CourtType   string
	BookingDate string
	StartTime   string
	EndTime     string
	TotalPrice  string
	Status      string
	CanCancel   bool
}

// AdminBookingsPage contains all booking information for administrators.
type AdminBookingsPage struct {
	User     Session
	Bookings []AdminBookingRow
	Message  string
	Success  bool
}

// courtAvailabilityHandler displays available time slots for a court.
func courtAvailabilityHandler(w http.ResponseWriter, r *http.Request, s Session) {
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
		log.Println("Failed to retrieve court:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Get today's date.
	now := time.Now()
	today := now.Format("2006-01-02")

	// Get the date selected by the user.
	bookingDate := r.URL.Query().Get("date")

	// Use today if no date was selected.
	if bookingDate == "" {
		bookingDate = today
	}

	page := AvailabilityPage{
		User:         s,
		Court:        court,
		BookingDate:  bookingDate,
		Today:        today,
		BookingError: r.URL.Query().Get("error") == "slot-booked",
	}

	// Validate the selected date.
	selectedDate, err := time.ParseInLocation(
		"2006-01-02",
		bookingDate,
		time.Local,
	)

	if err != nil {
		page.Message = "Please select a valid booking date."
		renderAvailabilityPage(w, page)
		return
	}

	bookingDate = selectedDate.Format("2006-01-02")
	page.BookingDate = bookingDate

	// Store existing booking times.
	type bookedTime struct {
		Start string
		End   string
	}

	var bookedSlots []bookedTime

	// Retrieve confirmed bookings for this court and date.
	if bookingDate >= today {
		rows, err := db.Query(
			`SELECT
				TIME_FORMAT(start_time, '%H:%i:%s'),
				TIME_FORMAT(end_time, '%H:%i:%s')
			FROM bookings
			WHERE court_id = ?
				AND booking_date = ?
				AND status = 'confirmed'`,
			id,
			bookingDate,
		)

		if err != nil {
			log.Println("Failed to retrieve bookings:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		for rows.Next() {
			var booking bookedTime

			if err := rows.Scan(
				&booking.Start,
				&booking.End,
			); err != nil {
				rows.Close()
				log.Println("Failed to scan booking:", err)
				http.Error(w, "Server error", http.StatusInternalServerError)
				return
			}

			bookedSlots = append(bookedSlots, booking)
		}

		if err := rows.Err(); err != nil {
			rows.Close()
			log.Println("Failed while reading bookings:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		rows.Close()
	}

	// Generate one-hour slots from 08:00 until 22:00.
	for hour := 8; hour < 22; hour++ {
		start := time.Date(
			selectedDate.Year(),
			selectedDate.Month(),
			selectedDate.Day(),
			hour,
			0,
			0,
			0,
			time.Local,
		)

		end := start.Add(time.Hour)

		startText := start.Format("15:04")
		endText := end.Format("15:04")

		startSQL := start.Format("15:04:05")
		endSQL := end.Format("15:04:05")

		slot := AvailabilitySlot{
			StartTime: startText,
			EndTime:   endText,
			Status:    "Available",
			Available: true,
		}

		// A past date cannot be booked.
		if bookingDate < today {
			slot.Status = "Past date"
			slot.Available = false

			// A slot that has already started cannot be booked.
		} else if bookingDate == today && !start.After(now) {
			slot.Status = "Time passed"
			slot.Available = false

		} else {
			// Check whether this slot overlaps an existing booking.
			for _, booking := range bookedSlots {
				overlaps := startSQL < booking.End &&
					endSQL > booking.Start

				if overlaps {
					slot.Status = "Booked"
					slot.Available = false
					break
				}
			}
		}

		page.Slots = append(page.Slots, slot)
	}

	renderAvailabilityPage(w, page)
}

// renderAvailabilityPage renders the availability HTML template.
func renderAvailabilityPage(w http.ResponseWriter, page AvailabilityPage) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tpl.ExecuteTemplate(w, "availability.html", page); err != nil {
		log.Println("Failed to render availability page:", err)
	}
}

// createBookingHandler processes a player's court reservation.
func createBookingHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Read the submitted form.
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form submission.", http.StatusBadRequest)
		return
	}

	// Get the selected court.
	courtID, err := strconv.Atoi(r.FormValue("court_id"))
	if err != nil || courtID <= 0 {
		http.Error(w, "Invalid court ID.", http.StatusBadRequest)
		return
	}

	// Get the selected date.
	bookingDate := r.FormValue("booking_date")

	selectedDate, err := time.ParseInLocation(
		"2006-01-02",
		bookingDate,
		time.Local,
	)

	if err != nil || selectedDate.Format("2006-01-02") != bookingDate {
		http.Error(w, "Invalid booking date.", http.StatusBadRequest)
		return
	}

	// Get the selected starting time.
	startTimeValue := r.FormValue("start_time")

	startClock, err := time.Parse("15:04", startTimeValue)
	if err != nil {
		http.Error(w, "Invalid booking time.", http.StatusBadRequest)
		return
	}

	// Only whole-hour slots from 08:00 to 21:00 are allowed.
	if startClock.Minute() != 0 ||
		startClock.Hour() < 8 ||
		startClock.Hour() >= 22 {
		http.Error(w, "Invalid booking time slot.", http.StatusBadRequest)
		return
	}

	// Calculate the end time automatically.
	endClock := startClock.Add(time.Hour)

	startTime := startClock.Format("15:04:05")
	endTime := endClock.Format("15:04:05")

	// Prevent booking in the past.
	now := time.Now()

	bookingStart := time.Date(
		selectedDate.Year(),
		selectedDate.Month(),
		selectedDate.Day(),
		startClock.Hour(),
		startClock.Minute(),
		0,
		0,
		time.Local,
	)

	if !bookingStart.After(now) {
		http.Error(w, "You cannot book a court in the past.", http.StatusBadRequest)
		return
	}

	// Start a database transaction.
	tx, err := db.Begin()
	if err != nil {
		log.Println("Failed to start booking transaction:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Lock the selected court row.
	// This prevents simultaneous booking requests for the same court
	// from passing the availability check at the same time.
	var price string

	err = tx.QueryRow(
		`SELECT price_per_hour
		FROM courts
		WHERE id = ? AND is_active = TRUE
		FOR UPDATE`,
		courtID,
	).Scan(&price)

	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Court is not available.", http.StatusNotFound)
		return
	}

	if err != nil {
		log.Println("Failed to retrieve court price:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Check whether another confirmed booking overlaps this time slot.
	var bookingCount int

	err = tx.QueryRow(
		`SELECT COUNT(*)
		FROM bookings
		WHERE court_id = ?
			AND booking_date = ?
			AND status = 'confirmed'
			AND start_time < ?
			AND end_time > ?`,
		courtID,
		bookingDate,
		endTime,
		startTime,
	).Scan(&bookingCount)

	if err != nil {
		log.Println("Failed to check booking availability:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Redirect to the availability page if the slot is already booked.
	if bookingCount > 0 {
		http.Redirect(
			w,
			r,
			fmt.Sprintf(
				"/courts/%d/availability?date=%s&error=slot-booked",
				courtID,
				bookingDate,
			),
			http.StatusSeeOther,
		)
		return
	}

	// Convert the court price to a numeric value.
	basePrice, err := strconv.ParseFloat(price, 64)
	if err != nil {
		log.Println("Invalid court price:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Retrieve the player's active membership discount.
	discount, err := getMembershipDiscount(s.UserID)
	if err != nil {
		log.Println("Failed to retrieve membership discount:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Apply the membership discount to the booking price.
	totalPrice := fmt.Sprintf("%.2f", basePrice*(1-discount/100))

	// Create the booking using the logged-in user's ID.
	_, err = tx.Exec(
		`INSERT INTO bookings
		(user_id, court_id, booking_date, start_time, end_time, total_price, status)
		VALUES (?, ?, ?, ?, ?, ?, 'confirmed')`,
		s.UserID,
		courtID,
		bookingDate,
		startTime,
		endTime,
		totalPrice,
	)

	if err != nil {
		log.Println("Failed to create booking:", err)
		http.Error(w, "Could not create booking.", http.StatusInternalServerError)
		return
	}

	// Commit the transaction.
	if err := tx.Commit(); err != nil {
		log.Println("Failed to commit booking:", err)
		http.Error(w, "Could not complete booking.", http.StatusInternalServerError)
		return
	}

	// Return to the availability page.
	http.Redirect(
		w,
		r,
		fmt.Sprintf(
			"/courts/%d/availability?date=%s",
			courtID,
			bookingDate,
		),
		http.StatusSeeOther,
	)
}

// myBookingsHandler displays all bookings belonging to the logged-in user.
func myBookingsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := MyBookingsPage{
		User:     s,
		Bookings: []MyBookingRow{},
	}

	// Display a message after a cancellation or an unsuccessful request.
	switch r.URL.Query().Get("success") {
	case "cancelled":
		page.Message = "Your booking has been cancelled successfully."
		page.Success = true
	}

	switch r.URL.Query().Get("error") {
	case "not-found":
		page.Message = "Booking not found or you are not allowed to manage it."
	case "not-active":
		page.Message = "This booking has already been cancelled."
	case "started":
		page.Message = "This booking can no longer be cancelled because it has already started."
	}

	// Retrieve only bookings belonging to the logged-in user.
	rows, err := db.Query(
		`SELECT
			b.id,
			c.name,
			c.type,
			DATE_FORMAT(b.booking_date, '%Y-%m-%d'),
			TIME_FORMAT(b.start_time, '%H:%i:%s'),
			TIME_FORMAT(b.end_time, '%H:%i:%s'),
			CAST(b.total_price AS CHAR),
			b.status
		FROM bookings b
		JOIN courts c ON c.id = b.court_id
		WHERE b.user_id = ?
		ORDER BY b.booking_date DESC, b.start_time DESC`,
		s.UserID,
	)

	if err != nil {
		log.Println("Failed to retrieve user's bookings:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	now := time.Now()

	for rows.Next() {
		var booking MyBookingRow

		if err := rows.Scan(
			&booking.ID,
			&booking.CourtName,
			&booking.CourtType,
			&booking.BookingDate,
			&booking.StartTime,
			&booking.EndTime,
			&booking.TotalPrice,
			&booking.Status,
		); err != nil {
			log.Println("Failed to scan user's booking:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		// A user can cancel only a confirmed booking
		// that has not started yet.
		bookingStart, err := time.ParseInLocation(
			"2006-01-02 15:04:05",
			booking.BookingDate+" "+booking.StartTime,
			time.Local,
		)

		if err == nil {
			booking.CanCancel = booking.Status == "confirmed" &&
				bookingStart.After(now)
		}

		page.Bookings = append(page.Bookings, booking)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading user's bookings:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Render the My Bookings page.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tpl.ExecuteTemplate(w, "my_bookings.html", page); err != nil {
		log.Println("Failed to render My Bookings page:", err)
	}
}

// cancelBookingHandler cancels a booking belonging to the logged-in user.
func cancelBookingHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Get the booking ID from the URL.
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Start a database transaction.
	tx, err := db.Begin()
	if err != nil {
		log.Println("Failed to start cancellation transaction:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Retrieve and lock the booking.
	// The user ID condition prevents users from cancelling someone else's booking.
	var bookingDate string
	var startTime string
	var status string

	err = tx.QueryRow(
		`SELECT
			DATE_FORMAT(booking_date, '%Y-%m-%d'),
			TIME_FORMAT(start_time, '%H:%i:%s'),
			status
		FROM bookings
		WHERE id = ? AND user_id = ?
		FOR UPDATE`,
		id,
		s.UserID,
	).Scan(
		&bookingDate,
		&startTime,
		&status,
	)

	if errors.Is(err, sql.ErrNoRows) {
		http.Redirect(
			w,
			r,
			"/my-bookings?error=not-found",
			http.StatusSeeOther,
		)
		return
	}

	if err != nil {
		log.Println("Failed to retrieve booking for cancellation:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Only confirmed bookings can be cancelled.
	if status != "confirmed" {
		http.Redirect(
			w,
			r,
			"/my-bookings?error=not-active",
			http.StatusSeeOther,
		)
		return
	}

	// Prevent cancellation after the booking has started.
	bookingStart, err := time.ParseInLocation(
		"2006-01-02 15:04:05",
		bookingDate+" "+startTime,
		time.Local,
	)

	if err != nil {
		log.Println("Failed to parse booking date and time:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if !bookingStart.After(time.Now()) {
		http.Redirect(
			w,
			r,
			"/my-bookings?error=started",
			http.StatusSeeOther,
		)
		return
	}

	// Change the booking status instead of deleting its record.
	_, err = tx.Exec(
		`UPDATE bookings
		SET status = 'cancelled'
		WHERE id = ? AND user_id = ? AND status = 'confirmed'`,
		id,
		s.UserID,
	)

	if err != nil {
		log.Println("Failed to cancel booking:", err)
		http.Error(w, "Could not cancel booking.", http.StatusInternalServerError)
		return
	}

	// Commit the cancellation.
	if err := tx.Commit(); err != nil {
		log.Println("Failed to commit booking cancellation:", err)
		http.Error(w, "Could not complete cancellation.", http.StatusInternalServerError)
		return
	}

	// Return to the My Bookings page.
	http.Redirect(
		w,
		r,
		"/my-bookings?success=cancelled",
		http.StatusSeeOther,
	)
}

// adminBookingsHandler displays all customer bookings.
func adminBookingsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := AdminBookingsPage{
		User:     s,
		Bookings: []AdminBookingRow{},
	}

	// Display a message after an admin action.
	switch r.URL.Query().Get("success") {
	case "cancelled":
		page.Message = "Booking cancelled successfully."
		page.Success = true
	}

	switch r.URL.Query().Get("error") {
	case "not-found":
		page.Message = "Booking not found."
	case "not-active":
		page.Message = "This booking has already been cancelled."
	case "started":
		page.Message = "This booking can no longer be cancelled because it has already started."
	}

	// Retrieve all bookings, including cancelled bookings.
	rows, err := db.Query(
		`SELECT
			b.id,
			u.username,
			c.name,
			c.type,
			DATE_FORMAT(b.booking_date, '%Y-%m-%d'),
			TIME_FORMAT(b.start_time, '%H:%i:%s'),
			TIME_FORMAT(b.end_time, '%H:%i:%s'),
			CAST(b.total_price AS CHAR),
			b.status
		FROM bookings b
		JOIN users u ON u.id = b.user_id
		JOIN courts c ON c.id = b.court_id
		ORDER BY b.booking_date DESC, b.start_time DESC`,
	)

	if err != nil {
		log.Println("Failed to retrieve all bookings:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	now := time.Now()

	for rows.Next() {
		var booking AdminBookingRow

		if err := rows.Scan(
			&booking.ID,
			&booking.Username,
			&booking.CourtName,
			&booking.CourtType,
			&booking.BookingDate,
			&booking.StartTime,
			&booking.EndTime,
			&booking.TotalPrice,
			&booking.Status,
		); err != nil {
			log.Println("Failed to scan booking:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		// Only future confirmed bookings can be cancelled.
		bookingStart, err := time.ParseInLocation(
			"2006-01-02 15:04:05",
			booking.BookingDate+" "+booking.StartTime,
			time.Local,
		)

		if err == nil {
			booking.CanCancel = booking.Status == "confirmed" &&
				bookingStart.After(now)
		}

		page.Bookings = append(page.Bookings, booking)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading all bookings:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Render the Admin Booking Management page.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tpl.ExecuteTemplate(w, "admin_bookings.html", page); err != nil {
		log.Println("Failed to render Admin Bookings page:", err)
	}
}

// adminCancelBookingHandler allows an administrator to cancel any future confirmed booking.
func adminCancelBookingHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Get the booking ID from the URL.
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Start a database transaction.
	tx, err := db.Begin()
	if err != nil {
		log.Println("Failed to start admin cancellation transaction:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Retrieve and lock the selected booking.
	var bookingDate string
	var startTime string
	var status string

	err = tx.QueryRow(
		`SELECT
			DATE_FORMAT(booking_date, '%Y-%m-%d'),
			TIME_FORMAT(start_time, '%H:%i:%s'),
			status
		FROM bookings
		WHERE id = ?
		FOR UPDATE`,
		id,
	).Scan(&bookingDate, &startTime, &status)

	if errors.Is(err, sql.ErrNoRows) {
		http.Redirect(
			w,
			r,
			"/admin/bookings?error=not-found",
			http.StatusSeeOther,
		)
		return
	}

	if err != nil {
		log.Println("Failed to retrieve booking for admin cancellation:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Only confirmed bookings can be cancelled.
	if status != "confirmed" {
		http.Redirect(
			w,
			r,
			"/admin/bookings?error=not-active",
			http.StatusSeeOther,
		)
		return
	}

	// Prevent cancellation after the booking has started.
	bookingStart, err := time.ParseInLocation(
		"2006-01-02 15:04:05",
		bookingDate+" "+startTime,
		time.Local,
	)

	if err != nil {
		log.Println("Failed to parse booking date and time:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if !bookingStart.After(time.Now()) {
		http.Redirect(
			w,
			r,
			"/admin/bookings?error=started",
			http.StatusSeeOther,
		)
		return
	}

	// Update the booking status instead of deleting its record.
	_, err = tx.Exec(
		`UPDATE bookings
		SET status = 'cancelled'
		WHERE id = ? AND status = 'confirmed'`,
		id,
	)

	if err != nil {
		log.Println("Failed to cancel booking as admin:", err)
		http.Error(w, "Could not cancel booking.", http.StatusInternalServerError)
		return
	}

	// Commit the cancellation.
	if err := tx.Commit(); err != nil {
		log.Println("Failed to commit admin booking cancellation:", err)
		http.Error(w, "Could not complete cancellation.", http.StatusInternalServerError)
		return
	}

	http.Redirect(
		w,
		r,
		"/admin/bookings?success=cancelled",
		http.StatusSeeOther,
	)
}
