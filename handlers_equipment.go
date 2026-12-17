package main

import (
	"database/sql"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// EquipmentItem represents a club equipment item with real-time availability today.
type EquipmentItem struct {
	ID               int
	Name             string
	Description      string
	Stock            int
	InUseToday       int
	ReservedUpcoming int
	AvailableToday   int
	RentalPrice      float64
	DisplayPrice     float64
}

// EquipmentForm holds submitted equipment form values so invalid submissions keep user input.
type EquipmentForm struct {
	Name        string
	Description string
	Stock       string
	RentalPrice string
}

// EquipmentPage holds data rendered by templates/equipment.html.
type EquipmentPage struct {
	User            Session
	Items           []EquipmentItem
	Form            EquipmentForm
	Currency        string
	CurrencyWarning string
	Message         string
	Success         bool
}

// EquipmentEditPage holds data rendered by templates/equipment_edit.html.
type EquipmentEditPage struct {
	User    Session
	Item    EquipmentItem
	Message string
}

// RentalItem represents a rental row joined with user and equipment details.
type RentalItem struct {
	ID               int
	UserID           int
	Username         string
	EquipmentID      int
	EquipmentName    string
	Quantity         int
	RentalDate       string
	DueDate          string
	ActualReturnDate string
	TotalPrice       float64
	DisplayTotal     float64
	Status           string
}

// RentalForm holds submitted rental reservation form values.
type RentalForm struct {
	EquipmentID int
	Quantity    string
	RentalDate  string
	DueDate     string
}

// RentalsPage holds data rendered by templates/rentals.html.
type RentalsPage struct {
	User            Session
	Rentals         []RentalItem
	Equipment       []EquipmentItem
	Form            RentalForm
	StatusFilter    string
	Currency        string
	CurrencyWarning string
	Country         string
	Holidays        []PublicHoliday
	HolidayWarning  string
	MatchedHolidays []PublicHoliday
	Message         string
	Success         bool
}

// ---------- Shared Validation & Calculation Helpers ----------

func validateEquipmentInput(name, description string, stock int, price float64) string {
	switch {
	case name == "" || len([]rune(name)) > 100:
		return "Equipment name is required and must be at most 100 characters."
	case len([]rune(description)) > 2000:
		return "Description cannot exceed 2000 characters."
	case stock < 0 || stock > 100000:
		return "Stock must be between 0 and 100,000."
	case math.IsNaN(price) || math.IsInf(price, 0) || price <= 0 || price > 99999999.99:
		return "Rental price must be greater than 0 and at most 99,999,999.99."
	}
	return ""
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func validateRentalDates(rentalDateStr, dueDateStr string, now time.Time) (time.Time, time.Time, int, string) {
	rentalTime, err := time.Parse("2006-01-02", strings.TrimSpace(rentalDateStr))
	if err != nil {
		return time.Time{}, time.Time{}, 0, "Invalid rental start date."
	}

	dueTime, err := time.Parse("2006-01-02", strings.TrimSpace(dueDateStr))
	if err != nil {
		return time.Time{}, time.Time{}, 0, "Invalid due date."
	}

	today := dateOnly(now)
	if rentalTime.Before(today) {
		return time.Time{}, time.Time{}, 0, "Rental start date cannot be in the past."
	}

	if dueTime.Before(rentalTime) {
		return time.Time{}, time.Time{}, 0, "Due date must be on or after the rental date."
	}

	days := int(dueTime.Sub(rentalTime).Hours()/24) + 1
	if days < 1 || days > 90 {
		return time.Time{}, time.Time{}, 0, "Rental duration must be between 1 and 90 days."
	}

	return rentalTime, dueTime, days, ""
}

func calculateRentalTotal(unitPrice float64, quantity, days int) float64 {
	return roundCents(unitPrice * float64(quantity) * float64(days))
}

func isValidRentalStatusFilter(status string) bool {
	switch status {
	case "", "all", "reserved", "rented", "returned", "cancelled":
		return true
	default:
		return false
	}
}

// ---------- Shared Database Helpers ----------

func listEquipmentWithAvailability() ([]EquipmentItem, error) {
	rows, err := db.Query(`
		SELECT e.id, e.name, COALESCE(e.description, ''), e.stock, e.rental_price,
		       COALESCE(SUM(CASE
		           WHEN r.status = 'rented'
		             OR (r.status = 'reserved' AND r.rental_date <= CURDATE() AND r.due_date >= CURDATE())
		           THEN r.quantity ELSE 0 END), 0) AS in_use_today,
		       COALESCE(SUM(CASE
		           WHEN r.status = 'reserved' AND r.rental_date > CURDATE()
		           THEN r.quantity ELSE 0 END), 0) AS reserved_upcoming
		FROM equipment e
		LEFT JOIN rentals r ON r.equipment_id = e.id
		GROUP BY e.id, e.name, e.description, e.stock, e.rental_price
		ORDER BY e.id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []EquipmentItem
	for rows.Next() {
		var item EquipmentItem
		if err := rows.Scan(
			&item.ID,
			&item.Name,
			&item.Description,
			&item.Stock,
			&item.RentalPrice,
			&item.InUseToday,
			&item.ReservedUpcoming,
		); err != nil {
			return nil, err
		}
		item.AvailableToday = item.Stock - item.InUseToday
		if item.AvailableToday < 0 {
			item.AvailableToday = 0
		}
		item.DisplayPrice = item.RentalPrice
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func getEquipmentByID(id int) (EquipmentItem, error) {
	var item EquipmentItem
	err := db.QueryRow(`
		SELECT e.id, e.name, COALESCE(e.description, ''), e.stock, e.rental_price,
		       COALESCE(SUM(CASE
		           WHEN r.status = 'rented'
		             OR (r.status = 'reserved' AND r.rental_date <= CURDATE() AND r.due_date >= CURDATE())
		           THEN r.quantity ELSE 0 END), 0) AS in_use_today,
		       COALESCE(SUM(CASE
		           WHEN r.status = 'reserved' AND r.rental_date > CURDATE()
		           THEN r.quantity ELSE 0 END), 0) AS reserved_upcoming
		FROM equipment e
		LEFT JOIN rentals r ON r.equipment_id = e.id
		WHERE e.id = ?
		GROUP BY e.id, e.name, e.description, e.stock, e.rental_price
	`, id).Scan(
		&item.ID,
		&item.Name,
		&item.Description,
		&item.Stock,
		&item.RentalPrice,
		&item.InUseToday,
		&item.ReservedUpcoming,
	)
	if err != nil {
		return EquipmentItem{}, err
	}
	item.AvailableToday = item.Stock - item.InUseToday
	if item.AvailableToday < 0 {
		item.AvailableToday = 0
	}
	item.DisplayPrice = item.RentalPrice
	return item, nil
}

func listRentals(s Session, statusFilter string) ([]RentalItem, error) {
	query := `
		SELECT r.id, r.user_id, u.username, r.equipment_id, e.name, r.quantity,
		       DATE_FORMAT(r.rental_date, '%Y-%m-%d'),
		       DATE_FORMAT(r.due_date, '%Y-%m-%d'),
		       COALESCE(DATE_FORMAT(r.actual_return_date, '%Y-%m-%d'), ''),
		       r.total_price, r.status
		FROM rentals r
		JOIN users u ON r.user_id = u.id
		JOIN equipment e ON r.equipment_id = e.id
	`

	var conditions []string
	var args []any

	if !s.IsAdmin() {
		conditions = append(conditions, "r.user_id = ?")
		args = append(args, s.UserID)
	}

	if statusFilter != "" && statusFilter != "all" {
		conditions = append(conditions, "r.status = ?")
		args = append(args, statusFilter)
	}

	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY r.id DESC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rentals []RentalItem
	for rows.Next() {
		var rItem RentalItem
		if err := rows.Scan(
			&rItem.ID,
			&rItem.UserID,
			&rItem.Username,
			&rItem.EquipmentID,
			&rItem.EquipmentName,
			&rItem.Quantity,
			&rItem.RentalDate,
			&rItem.DueDate,
			&rItem.ActualReturnDate,
			&rItem.TotalPrice,
			&rItem.Status,
		); err != nil {
			return nil, err
		}
		rItem.DisplayTotal = rItem.TotalPrice
		rentals = append(rentals, rItem)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rentals, nil
}

// createRentalTx creates a rental reservation inside a transaction with row-level locking on equipment.
func createRentalTx(userID, equipmentID, quantity int, rentalDateStr, dueDateStr string, now time.Time) (int64, float64, string, int, error) {
	if equipmentID <= 0 {
		return 0, 0, "Please select a valid equipment item.", http.StatusBadRequest, nil
	}
	if quantity < 1 || quantity > 100 {
		return 0, 0, "Quantity must be between 1 and 100.", http.StatusBadRequest, nil
	}

	_, _, days, dateErr := validateRentalDates(rentalDateStr, dueDateStr, now)
	if dateErr != "" {
		return 0, 0, dateErr, http.StatusBadRequest, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, 0, "Server error.", http.StatusInternalServerError, err
	}
	defer tx.Rollback()

	var stock int
	var unitPrice float64
	var equipName string
	err = tx.QueryRow(`
		SELECT stock, rental_price, name
		FROM equipment
		WHERE id = ?
		FOR UPDATE
	`, equipmentID).Scan(&stock, &unitPrice, &equipName)
	if err == sql.ErrNoRows {
		return 0, 0, "Equipment not found.", http.StatusNotFound, nil
	}
	if err != nil {
		return 0, 0, "Server error.", http.StatusInternalServerError, err
	}

	var overlappingQty int
	err = tx.QueryRow(`
		SELECT COALESCE(SUM(quantity), 0)
		FROM rentals
		WHERE equipment_id = ?
		  AND status IN ('reserved', 'rented')
		  AND rental_date <= ?
		  AND due_date >= ?
	`, equipmentID, dueDateStr, rentalDateStr).Scan(&overlappingQty)
	if err != nil {
		return 0, 0, "Server error.", http.StatusInternalServerError, err
	}

	available := stock - overlappingQty
	if available < 0 {
		available = 0
	}
	if quantity > available {
		return 0, 0, fmt.Sprintf("Only %d unit(s) of %s are available for %s to %s.", available, equipName, rentalDateStr, dueDateStr), http.StatusConflict, nil
	}

	totalPrice := calculateRentalTotal(unitPrice, quantity, days)

	res, err := tx.Exec(`
		INSERT INTO rentals (user_id, equipment_id, quantity, rental_date, due_date, total_price, status)
		VALUES (?, ?, ?, ?, ?, ?, 'reserved')
	`, userID, equipmentID, quantity, rentalDateStr, dueDateStr, totalPrice)
	if err != nil {
		return 0, 0, "Could not create rental.", http.StatusInternalServerError, err
	}

	newID, err := res.LastInsertId()
	if err != nil {
		return 0, 0, "Server error.", http.StatusInternalServerError, err
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, "Server error.", http.StatusInternalServerError, err
	}

	return newID, totalPrice, "", http.StatusCreated, nil
}

// updateRentalStatus enforces RBAC, IDOR checks, and valid rental lifecycle transitions atomically.
func updateRentalStatus(rentalID int, targetStatus string, s Session) (string, int, error) {
	if targetStatus != "rented" && targetStatus != "returned" && targetStatus != "cancelled" {
		return "Invalid target status.", http.StatusBadRequest, nil
	}

	if (targetStatus == "rented" || targetStatus == "returned") && !s.IsAdmin() {
		return "Admins only.", http.StatusForbidden, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return "Server error.", http.StatusInternalServerError, err
	}
	defer tx.Rollback()

	var ownerID int
	var currentStatus string
	err = tx.QueryRow(`
		SELECT user_id, status
		FROM rentals
		WHERE id = ?
		FOR UPDATE
	`, rentalID).Scan(&ownerID, &currentStatus)
	if err == sql.ErrNoRows {
		return "Rental not found.", http.StatusNotFound, nil
	}
	if err != nil {
		return "Server error.", http.StatusInternalServerError, err
	}

	if !s.IsAdmin() && ownerID != s.UserID {
		return "Forbidden.", http.StatusForbidden, nil
	}

	validTransition := false
	switch targetStatus {
	case "rented":
		validTransition = currentStatus == "reserved"
	case "returned":
		validTransition = currentStatus == "reserved" || currentStatus == "rented"
	case "cancelled":
		validTransition = currentStatus == "reserved"
	}

	if !validTransition {
		return fmt.Sprintf("Cannot transition rental from '%s' to '%s'.", currentStatus, targetStatus), http.StatusConflict, nil
	}

	if targetStatus == "returned" {
		_, err = tx.Exec(`
			UPDATE rentals
			SET status = 'returned', actual_return_date = CURDATE()
			WHERE id = ?
		`, rentalID)
	} else {
		_, err = tx.Exec(`
			UPDATE rentals
			SET status = ?
			WHERE id = ?
		`, targetStatus, rentalID)
	}
	if err != nil {
		return "Could not update rental status.", http.StatusInternalServerError, err
	}

	if err := tx.Commit(); err != nil {
		return "Server error.", http.StatusInternalServerError, err
	}

	return "", http.StatusOK, nil
}

// ---------- HTML Page Handlers ----------

func equipmentHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := EquipmentPage{
		User:     s,
		Currency: equipmentBaseCurrency,
	}

	if reqCur := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency"))); isAllowedCurrency(reqCur) {
		page.Currency = reqCur
	}

	switch r.URL.Query().Get("result") {
	case "updated":
		page.Message = "Equipment updated successfully."
		page.Success = true
	case "deleted":
		page.Message = "Equipment deleted successfully."
		page.Success = true
	case "in_use":
		page.Message = "Cannot delete equipment that has existing rental records."
	}

	if r.Method == http.MethodPost {
		if !s.IsAdmin() {
			http.Error(w, "403 - Forbidden", http.StatusForbidden)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form submission", http.StatusBadRequest)
			return
		}

		name := strings.TrimSpace(r.FormValue("name"))
		description := strings.TrimSpace(r.FormValue("description"))
		stockRaw := strings.TrimSpace(r.FormValue("stock"))
		priceRaw := strings.TrimSpace(r.FormValue("rental_price"))

		page.Form = EquipmentForm{
			Name:        name,
			Description: description,
			Stock:       stockRaw,
			RentalPrice: priceRaw,
		}

		stock, stockErr := strconv.Atoi(stockRaw)
		price, priceErr := strconv.ParseFloat(priceRaw, 64)

		switch {
		case stockErr != nil:
			page.Message = "Stock must be a valid integer."
		case priceErr != nil:
			page.Message = "Rental price must be a valid number."
		default:
			if msg := validateEquipmentInput(name, description, stock, price); msg != "" {
				page.Message = msg
			} else {
				price = roundCents(price)
				_, err := db.Exec(`
					INSERT INTO equipment (name, description, stock, rental_price)
					VALUES (?, ?, ?, ?)
				`, name, description, stock, price)

				switch {
				case err == nil:
					page.Message = "Equipment added successfully."
					page.Success = true
					page.Form = EquipmentForm{}
				case mysqlErrNo(err) == 1062:
					page.Message = "An equipment item with this name already exists."
				default:
					log.Println("Equipment insert error:", err)
					page.Message = "Could not add equipment."
				}
			}
		}
	}

	items, err := listEquipmentWithAvailability()
	if err != nil {
		log.Println("List equipment error:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if page.Currency != equipmentBaseCurrency {
		rate, err := fetchExchangeRate(equipmentBaseCurrency, page.Currency)
		if err != nil {
			log.Println("Frankfurter API error:", err)
			page.Currency = equipmentBaseCurrency
			page.CurrencyWarning = "Live currency conversion is temporarily unavailable; displaying prices in EUR."
		} else {
			for i := range items {
				items[i].DisplayPrice = items[i].RentalPrice * rate
			}
		}
	}

	page.Items = items
	tpl.ExecuteTemplate(w, "equipment.html", page)
}

func equipmentEditHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "Invalid equipment ID", http.StatusBadRequest)
		return
	}

	item, err := getEquipmentByID(id)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Println("Get equipment error:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	page := EquipmentEditPage{
		User: s,
		Item: item,
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form submission", http.StatusBadRequest)
			return
		}

		name := strings.TrimSpace(r.FormValue("name"))
		description := strings.TrimSpace(r.FormValue("description"))
		stock, stockErr := strconv.Atoi(strings.TrimSpace(r.FormValue("stock")))
		price, priceErr := strconv.ParseFloat(strings.TrimSpace(r.FormValue("rental_price")), 64)

		page.Item.Name = name
		page.Item.Description = description

		switch {
		case stockErr != nil:
			page.Message = "Stock must be a valid integer."
		case priceErr != nil:
			page.Message = "Rental price must be a valid number."
		default:
			page.Item.Stock = stock
			page.Item.RentalPrice = price
			if msg := validateEquipmentInput(name, description, stock, price); msg != "" {
				page.Message = msg
			} else if stock < item.InUseToday {
				page.Message = fmt.Sprintf("Stock cannot be lower than the %d unit(s) currently reserved or rented.", item.InUseToday)
			} else {
				price = roundCents(price)
				_, err := db.Exec(`
					UPDATE equipment
					SET name = ?, description = ?, stock = ?, rental_price = ?
					WHERE id = ?
				`, name, description, stock, price, id)

				switch {
				case err == nil:
					http.Redirect(w, r, "/equipment?result=updated", http.StatusSeeOther)
					return
				case mysqlErrNo(err) == 1062:
					page.Message = "An equipment item with this name already exists."
				default:
					log.Println("Equipment update error:", err)
					page.Message = "Could not update equipment."
				}
			}
		}
	}

	tpl.ExecuteTemplate(w, "equipment_edit.html", page)
}

func equipmentDeleteHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "Invalid equipment ID", http.StatusBadRequest)
		return
	}

	result, err := db.Exec("DELETE FROM equipment WHERE id = ?", id)
	if err != nil {
		if mysqlErrNo(err) == 1451 {
			http.Redirect(w, r, "/equipment?result=in_use", http.StatusSeeOther)
			return
		}
		log.Println("Equipment delete error:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	affected, err := result.RowsAffected()
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	if affected == 0 {
		http.NotFound(w, r)
		return
	}

	http.Redirect(w, r, "/equipment?result=deleted", http.StatusSeeOther)
}

func rentalsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	now := time.Now()
	todayStr := now.Format("2006-01-02")

	page := RentalsPage{
		User:         s,
		StatusFilter: "all",
		Currency:     equipmentBaseCurrency,
		Country:      "ID",
		Form: RentalForm{
			Quantity:   "1",
			RentalDate: todayStr,
			DueDate:    todayStr,
		},
	}

	if reqCur := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency"))); isAllowedCurrency(reqCur) {
		page.Currency = reqCur
	}
	if reqCountry := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country"))); isAllowedHolidayCountry(reqCountry) {
		page.Country = reqCountry
	}
	if reqStatus := strings.TrimSpace(r.URL.Query().Get("status")); isValidRentalStatusFilter(reqStatus) && reqStatus != "" {
		page.StatusFilter = reqStatus
	}
	if eqID, err := strconv.Atoi(r.URL.Query().Get("equipment_id")); err == nil && eqID > 0 {
		page.Form.EquipmentID = eqID
	}

	switch r.URL.Query().Get("result") {
	case "rented":
		page.Message = "Rental marked as picked up (rented)."
		page.Success = true
	case "returned":
		page.Message = "Rental marked as returned."
		page.Success = true
	case "cancelled":
		page.Message = "Rental reservation cancelled."
		page.Success = true
	case "conflict":
		page.Message = "Action could not be completed due to the rental's current status."
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form submission", http.StatusBadRequest)
			return
		}

		eqID, eqErr := strconv.Atoi(strings.TrimSpace(r.FormValue("equipment_id")))
		qtyRaw := strings.TrimSpace(r.FormValue("quantity"))
		qty, qtyErr := strconv.Atoi(qtyRaw)
		rentalDate := strings.TrimSpace(r.FormValue("rental_date"))
		dueDate := strings.TrimSpace(r.FormValue("due_date"))

		page.Form = RentalForm{
			EquipmentID: eqID,
			Quantity:    qtyRaw,
			RentalDate:  rentalDate,
			DueDate:     dueDate,
		}

		switch {
		case eqErr != nil || eqID <= 0:
			page.Message = "Please select a valid equipment item."
		case qtyErr != nil:
			page.Message = "Quantity must be a valid whole number."
		default:
			_, total, errMsg, _, internalErr := createRentalTx(s.UserID, eqID, qty, rentalDate, dueDate, now)
			if internalErr != nil {
				log.Println("Create rental error:", internalErr)
				page.Message = "Server error while reserving equipment."
			} else if errMsg != "" {
				page.Message = errMsg
			} else {
				page.Message = fmt.Sprintf("Equipment reserved successfully! Total: %s", formatEquipmentMoney(total, equipmentBaseCurrency))
				page.Success = true
			}
		}
	}

	equipList, err := listEquipmentWithAvailability()
	if err != nil {
		log.Println("Equipment query error:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	rentals, err := listRentals(s, page.StatusFilter)
	if err != nil {
		log.Println("Rentals query error:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if page.Currency != equipmentBaseCurrency {
		rate, err := fetchExchangeRate(equipmentBaseCurrency, page.Currency)
		if err != nil {
			log.Println("Frankfurter API error:", err)
			page.Currency = equipmentBaseCurrency
			page.CurrencyWarning = "Live currency conversion is temporarily unavailable; displaying prices in EUR."
		} else {
			for i := range equipList {
				equipList[i].DisplayPrice = equipList[i].RentalPrice * rate
			}
			for i := range rentals {
				rentals[i].DisplayTotal = rentals[i].TotalPrice * rate
			}
		}
	}

	holidays, err := fetchPublicHolidays(now.Year(), page.Country)
	if err != nil {
		log.Println("Nager.Date API error:", err)
		page.HolidayWarning = "Public holiday schedule is temporarily unavailable."
	} else {
		page.Holidays = upcomingHolidays(holidays, now, 5)
		if page.Form.RentalDate != "" && page.Form.DueDate != "" {
			page.MatchedHolidays = holidaysInDateRange(holidays, page.Form.RentalDate, page.Form.DueDate)
		}
	}

	page.Equipment = equipList
	page.Rentals = rentals

	tpl.ExecuteTemplate(w, "rentals.html", page)
}

func rentalStatusPostHandler(targetStatus string) protectedHandler {
	return func(w http.ResponseWriter, r *http.Request, s Session) {
		id, ok := pathID(r)
		if !ok {
			http.Error(w, "Invalid rental ID", http.StatusBadRequest)
			return
		}

		errMsg, status, internalErr := updateRentalStatus(id, targetStatus, s)
		if internalErr != nil {
			log.Println("Update rental status error:", internalErr)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}
		if status == http.StatusForbidden {
			http.Error(w, "403 - Forbidden", http.StatusForbidden)
			return
		}
		if status == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		if status == http.StatusConflict || errMsg != "" {
			http.Redirect(w, r, "/rentals?result=conflict", http.StatusSeeOther)
			return
		}

		http.Redirect(w, r, "/rentals?result="+targetStatus, http.StatusSeeOther)
	}
}
