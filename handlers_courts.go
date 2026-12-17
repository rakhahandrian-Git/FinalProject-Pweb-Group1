package main

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// CourtRow stores information about one court.
type CourtRow struct {
	ID           int
	Name         string
	Type         string
	PricePerHour string
	IsActive     bool
}

// CourtForm stores values submitted through the court form.
type CourtForm struct {
	Name         string
	Type         string
	PricePerHour string
	IsActive     bool
}

// CourtsPage contains the data displayed on the courts page.
type CourtsPage struct {
	User    Session
	Courts  []CourtRow
	Form    CourtForm
	Message string
	Success bool
}

// CourtEditPage contains the data for editing a court.
type CourtEditPage struct {
	User    Session
	Court   CourtRow
	Message string
}

// Price must fit DECIMAL(10,2).
var courtPricePattern = regexp.MustCompile(`^\d{1,8}(\.\d{1,2})?$`)

// validateCourtForm checks the submitted court information.
func validateCourtForm(form CourtForm) string {
	switch {
	case form.Name == "":
		return "Court name is required."

	case utf8.RuneCountInString(form.Name) > 100:
		return "Court name cannot exceed 100 characters."

	case form.Type != "indoor" && form.Type != "outdoor":
		return "Invalid court type."

	case !courtPricePattern.MatchString(form.PricePerHour):
		return "Enter a valid price with up to 2 decimal places."
	}

	price, err := strconv.ParseFloat(form.PricePerHour, 64)
	if err != nil || price <= 0 {
		return "Price must be greater than zero."
	}

	return ""
}

// parseCourtForm reads and validates the submitted form.
func parseCourtForm(r *http.Request) (CourtForm, string) {
	if err := r.ParseForm(); err != nil {
		return CourtForm{}, "Invalid form submission."
	}

	status := r.FormValue("is_active")

	if status != "true" && status != "false" {
		return CourtForm{}, "Invalid court status."
	}

	form := CourtForm{
		Name:         strings.TrimSpace(r.FormValue("name")),
		Type:         strings.TrimSpace(r.FormValue("type")),
		PricePerHour: strings.TrimSpace(r.FormValue("price_per_hour")),
		IsActive:     status == "true",
	}

	if message := validateCourtForm(form); message != "" {
		return form, message
	}

	return form, ""
}

// setCourtResultMessage displays messages after court operations.
func setCourtResultMessage(page *CourtsPage, result string) {
	switch result {
	case "created":
		page.Message = "Court added successfully."
		page.Success = true

	case "updated":
		page.Message = "Court updated successfully."
		page.Success = true

	case "deleted":
		page.Message = "Court deleted successfully."
		page.Success = true

	case "deactivated":
		page.Message = "Court has booking history, so it was deactivated instead."
		page.Success = true
	}
}

// courtsHandler displays courts and handles court creation.
func courtsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := CourtsPage{
		User: s,
		Form: CourtForm{
			Type:     "indoor",
			IsActive: true,
		},
	}

	// Display the result of the previous operation.
	setCourtResultMessage(&page, r.URL.Query().Get("result"))

	// Handle court creation.
	if r.Method == http.MethodPost {
		form, message := parseCourtForm(r)
		page.Form = form

		if message != "" {
			page.Message = message
		} else {
			_, err := db.Exec(
				`INSERT INTO courts
				(name, type, price_per_hour, is_active)
				VALUES (?, ?, ?, ?)`,
				form.Name,
				form.Type,
				form.PricePerHour,
				form.IsActive,
			)

			switch {
			case err == nil:
				http.Redirect(
					w,
					r,
					"/courts?result=created",
					http.StatusSeeOther,
				)
				return

			case mysqlErrNo(err) == 1062:
				page.Message = "A court with this name already exists."

			default:
				log.Println("Failed to add court:", err)
				page.Message = "Could not add the court."
			}
		}
	}

	// Admin can see all courts.
	// Players can only see active courts.
	query := `
		SELECT id, name, type, price_per_hour, is_active
		FROM courts
	`

	if !s.IsAdmin() {
		query += ` WHERE is_active = TRUE`
	}

	query += ` ORDER BY id`

	rows, err := db.Query(query)
	if err != nil {
		log.Println("Failed to retrieve courts:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var court CourtRow

		if err := rows.Scan(
			&court.ID,
			&court.Name,
			&court.Type,
			&court.PricePerHour,
			&court.IsActive,
		); err != nil {
			log.Println("Failed to scan court:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		page.Courts = append(page.Courts, court)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading courts:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if err := tpl.ExecuteTemplate(w, "courts.html", page); err != nil {
		log.Println("Failed to render courts page:", err)
	}
}

// courtEditHandler displays the edit form and processes court updates.
func courtEditHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Get the court ID from the URL.
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Retrieve the existing court.
	var court CourtRow

	err := db.QueryRow(
		`SELECT id, name, type, price_per_hour, is_active
		FROM courts
		WHERE id = ?`,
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

	page := CourtEditPage{
		User:  s,
		Court: court,
	}

	// Process the submitted edit form.
	if r.Method == http.MethodPost {
		form, message := parseCourtForm(r)

		page.Court.Name = form.Name
		page.Court.Type = form.Type
		page.Court.PricePerHour = form.PricePerHour
		page.Court.IsActive = form.IsActive

		if message != "" {
			page.Message = message
		} else {
			_, err := db.Exec(
				`UPDATE courts
				SET name = ?, type = ?, price_per_hour = ?, is_active = ?
				WHERE id = ?`,
				form.Name,
				form.Type,
				form.PricePerHour,
				form.IsActive,
				id,
			)

			switch {
			case err == nil:
				http.Redirect(
					w,
					r,
					"/courts?result=updated",
					http.StatusSeeOther,
				)
				return

			case mysqlErrNo(err) == 1062:
				page.Message = "A court with this name already exists."

			default:
				log.Println("Failed to update court:", err)
				page.Message = "Could not update the court."
			}
		}
	}

	// Display the edit form.
	if err := tpl.ExecuteTemplate(w, "court_form.html", page); err != nil {
		log.Println("Failed to render court edit page:", err)
	}
}

// courtDeleteHandler deletes a court or deactivates it if it has booking history.
func courtDeleteHandler(w http.ResponseWriter, r *http.Request, s Session) {
	// Get the court ID from the URL.
	id, ok := pathID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}

	// Start a database transaction.
	tx, err := db.Begin()
	if err != nil {
		log.Println("Failed to start transaction:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Lock the court row while checking its booking history.
	var courtID int

	err = tx.QueryRow(
		"SELECT id FROM courts WHERE id = ? FOR UPDATE",
		id,
	).Scan(&courtID)

	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}

	if err != nil {
		log.Println("Failed to retrieve court:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Check whether the court has any booking history.
	var bookingCount int

	err = tx.QueryRow(
		"SELECT COUNT(*) FROM bookings WHERE court_id = ?",
		id,
	).Scan(&bookingCount)

	if err != nil {
		log.Println("Failed to check court bookings:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	var result string

	if bookingCount > 0 {
		// Keep the booking history and deactivate the court.
		_, err = tx.Exec(
			"UPDATE courts SET is_active = FALSE WHERE id = ?",
			id,
		)

		result = "deactivated"
	} else {
		// Permanently delete the court if it has no booking history.
		_, err = tx.Exec(
			"DELETE FROM courts WHERE id = ?",
			id,
		)

		result = "deleted"
	}

	if err != nil {
		log.Println("Failed to remove court:", err)
		http.Error(w, "Could not remove the court.", http.StatusInternalServerError)
		return
	}

	// Commit the transaction.
	if err := tx.Commit(); err != nil {
		log.Println("Failed to commit court removal:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Return to the court list.
	http.Redirect(
		w,
		r,
		"/courts?result="+result,
		http.StatusSeeOther,
	)
}
