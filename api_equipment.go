package main

import (
	"database/sql"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type EquipmentJSON struct {
	ID               int     `json:"id"`
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	Stock            int     `json:"stock"`
	InUseToday       int     `json:"in_use_today"`
	ReservedUpcoming int     `json:"reserved_upcoming"`
	AvailableToday   int     `json:"available_today"`
	RentalPrice      float64 `json:"rental_price"`
	Currency         string  `json:"currency"`
}

type RentalJSON struct {
	ID               int     `json:"id"`
	UserID           int     `json:"user_id"`
	Username         string  `json:"username"`
	EquipmentID      int     `json:"equipment_id"`
	EquipmentName    string  `json:"equipment_name"`
	Quantity         int     `json:"quantity"`
	RentalDate       string  `json:"rental_date"`
	DueDate          string  `json:"due_date"`
	ActualReturnDate string  `json:"actual_return_date,omitempty"`
	TotalPrice       float64 `json:"total_price"`
	Currency         string  `json:"currency"`
	Status           string  `json:"status"`
}

func equipmentToJSON(item EquipmentItem, currency string, rate float64) EquipmentJSON {
	return EquipmentJSON{
		ID:               item.ID,
		Name:             item.Name,
		Description:      item.Description,
		Stock:            item.Stock,
		InUseToday:       item.InUseToday,
		ReservedUpcoming: item.ReservedUpcoming,
		AvailableToday:   item.AvailableToday,
		RentalPrice:      roundCents(item.RentalPrice * rate),
		Currency:         currency,
	}
}

func rentalToJSON(rItem RentalItem, currency string, rate float64) RentalJSON {
	return RentalJSON{
		ID:               rItem.ID,
		UserID:           rItem.UserID,
		Username:         rItem.Username,
		EquipmentID:      rItem.EquipmentID,
		EquipmentName:    rItem.EquipmentName,
		Quantity:         rItem.Quantity,
		RentalDate:       rItem.RentalDate,
		DueDate:          rItem.DueDate,
		ActualReturnDate: rItem.ActualReturnDate,
		TotalPrice:       roundCents(rItem.TotalPrice * rate),
		Currency:         currency,
		Status:           rItem.Status,
	}
}

func resolveAPICurrency(w http.ResponseWriter, r *http.Request) (string, float64, bool) {
	reqCur := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency")))
	if reqCur == "" {
		return equipmentBaseCurrency, 1, true
	}
	if !isAllowedCurrency(reqCur) {
		writeError(w, http.StatusBadRequest, "Unsupported currency. Allowed: EUR, IDR, USD.")
		return "", 0, false
	}
	rate, err := fetchExchangeRate(equipmentBaseCurrency, reqCur)
	if err != nil {
		log.Println("Frankfurter API error:", err)
		writeError(w, http.StatusBadGateway, "Currency conversion service is unavailable.")
		return "", 0, false
	}
	return reqCur, rate, true
}

func apiEquipmentListHandler(w http.ResponseWriter, r *http.Request, s Session) {
	currency, rate, ok := resolveAPICurrency(w, r)
	if !ok {
		return
	}

	items, err := listEquipmentWithAvailability()
	if err != nil {
		log.Println("API list equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	out := make([]EquipmentJSON, 0, len(items))
	for _, item := range items {
		out = append(out, equipmentToJSON(item, currency, rate))
	}
	writeJSON(w, http.StatusOK, out)
}

func apiEquipmentDetailHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid equipment ID.")
		return
	}

	currency, rate, ok := resolveAPICurrency(w, r)
	if !ok {
		return
	}

	item, err := getEquipmentByID(id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Equipment not found.")
		return
	}
	if err != nil {
		log.Println("API get equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	writeJSON(w, http.StatusOK, equipmentToJSON(item, currency, rate))
}

func apiEquipmentCreateHandler(w http.ResponseWriter, r *http.Request, s Session) {
	var in struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Stock       int     `json:"stock"`
		RentalPrice float64 `json:"rental_price"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if msg := validateEquipmentInput(in.Name, in.Description, in.Stock, in.RentalPrice); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	price := roundCents(in.RentalPrice)
	res, err := db.Exec(`
		INSERT INTO equipment (name, description, stock, rental_price)
		VALUES (?, ?, ?, ?)
	`, in.Name, in.Description, in.Stock, price)
	if err != nil {
		if mysqlErrNo(err) == 1062 {
			writeError(w, http.StatusConflict, "An equipment item with this name already exists.")
			return
		}
		log.Println("API create equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Could not create equipment.")
		return
	}

	newID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	item, err := getEquipmentByID(int(newID))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	writeJSON(w, http.StatusCreated, equipmentToJSON(item, equipmentBaseCurrency, 1))
}

func apiEquipmentUpdateHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid equipment ID.")
		return
	}

	existing, err := getEquipmentByID(id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Equipment not found.")
		return
	}
	if err != nil {
		log.Println("API get equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	var in struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Stock       int     `json:"stock"`
		RentalPrice float64 `json:"rental_price"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if msg := validateEquipmentInput(in.Name, in.Description, in.Stock, in.RentalPrice); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	if in.Stock < existing.InUseToday {
		writeError(w, http.StatusConflict, "Stock cannot be lower than units currently reserved or rented.")
		return
	}

	price := roundCents(in.RentalPrice)
	_, err = db.Exec(`
		UPDATE equipment
		SET name = ?, description = ?, stock = ?, rental_price = ?
		WHERE id = ?
	`, in.Name, in.Description, in.Stock, price, id)
	if err != nil {
		if mysqlErrNo(err) == 1062 {
			writeError(w, http.StatusConflict, "An equipment item with this name already exists.")
			return
		}
		log.Println("API update equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Could not update equipment.")
		return
	}

	updated, err := getEquipmentByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	writeJSON(w, http.StatusOK, equipmentToJSON(updated, equipmentBaseCurrency, 1))
}

func apiEquipmentDeleteHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid equipment ID.")
		return
	}

	res, err := db.Exec("DELETE FROM equipment WHERE id = ?", id)
	if err != nil {
		if mysqlErrNo(err) == 1451 {
			writeError(w, http.StatusConflict, "Cannot delete equipment with existing rental records.")
			return
		}
		log.Println("API delete equipment error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	affected, err := res.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "Equipment not found.")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func apiRentalsListHandler(w http.ResponseWriter, r *http.Request, s Session) {
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if !isValidRentalStatusFilter(statusFilter) {
		writeError(w, http.StatusBadRequest, "Invalid status filter.")
		return
	}

	currency, rate, ok := resolveAPICurrency(w, r)
	if !ok {
		return
	}

	rentals, err := listRentals(s, statusFilter)
	if err != nil {
		log.Println("API list rentals error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	out := make([]RentalJSON, 0, len(rentals))
	for _, rItem := range rentals {
		out = append(out, rentalToJSON(rItem, currency, rate))
	}
	writeJSON(w, http.StatusOK, out)
}

func apiRentalDetailHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid rental ID.")
		return
	}

	var rItem RentalItem
	err := db.QueryRow(`
		SELECT r.id, r.user_id, u.username, r.equipment_id, e.name, r.quantity,
		       DATE_FORMAT(r.rental_date, '%Y-%m-%d'),
		       DATE_FORMAT(r.due_date, '%Y-%m-%d'),
		       COALESCE(DATE_FORMAT(r.actual_return_date, '%Y-%m-%d'), ''),
		       r.total_price, r.status
		FROM rentals r
		JOIN users u ON r.user_id = u.id
		JOIN equipment e ON r.equipment_id = e.id
		WHERE r.id = ?
	`, id).Scan(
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
	)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "Rental not found.")
		return
	}
	if err != nil {
		log.Println("API get rental error:", err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	if !s.IsAdmin() && rItem.UserID != s.UserID {
		writeError(w, http.StatusForbidden, "Forbidden.")
		return
	}

	writeJSON(w, http.StatusOK, rentalToJSON(rItem, equipmentBaseCurrency, 1))
}

func apiRentalCreateHandler(w http.ResponseWriter, r *http.Request, s Session) {
	var in struct {
		EquipmentID int    `json:"equipment_id"`
		Quantity    int    `json:"quantity"`
		RentalDate  string `json:"rental_date"`
		DueDate     string `json:"due_date"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	newID, totalPrice, errMsg, status, internalErr := createRentalTx(
		s.UserID,
		in.EquipmentID,
		in.Quantity,
		in.RentalDate,
		in.DueDate,
		time.Now(),
	)
	if internalErr != nil {
		log.Println("API create rental error:", internalErr)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":           newID,
		"user_id":      s.UserID,
		"equipment_id": in.EquipmentID,
		"quantity":     in.Quantity,
		"rental_date":  strings.TrimSpace(in.RentalDate),
		"due_date":     strings.TrimSpace(in.DueDate),
		"total_price":  totalPrice,
		"currency":     equipmentBaseCurrency,
		"status":       "reserved",
	})
}

func apiRentalStatusHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid rental ID.")
		return
	}

	var in struct {
		Status string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}

	errMsg, status, internalErr := updateRentalStatus(id, strings.TrimSpace(in.Status), s)
	if internalErr != nil {
		log.Println("API update rental status error:", internalErr)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	if errMsg != "" {
		writeError(w, status, errMsg)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":     id,
		"status": strings.TrimSpace(in.Status),
	})
}

func apiEquipmentHolidaysHandler(w http.ResponseWriter, r *http.Request, s Session) {
	now := time.Now()
	year := now.Year()
	if yearRaw := strings.TrimSpace(r.URL.Query().Get("year")); yearRaw != "" {
		parsed, err := strconv.Atoi(yearRaw)
		if err != nil || parsed < 2020 || parsed > 2035 {
			writeError(w, http.StatusBadRequest, "Year must be between 2020 and 2035.")
			return
		}
		year = parsed
	}

	country := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country")))
	if country == "" {
		country = "ID"
	}
	if !isAllowedHolidayCountry(country) {
		writeError(w, http.StatusBadRequest, "Unsupported country. Allowed: ID, FR, ES, US.")
		return
	}

	holidays, err := fetchPublicHolidays(year, country)
	if err != nil {
		log.Println("Nager.Date API error:", err)
		writeError(w, http.StatusBadGateway, "Public holiday service is unavailable.")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"year":     year,
		"country":  country,
		"holidays": upcomingHolidays(holidays, now, 10),
	})
}
