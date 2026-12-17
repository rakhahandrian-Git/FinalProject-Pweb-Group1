package main

import (
	"database/sql"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
)

type MembershipPlan struct {
	ID              int
	Name            string
	DurationMonths  int
	Price           float64
	DiscountPercent float64
}

type MembershipPlansPage struct {
	User            Session
	Plans           []MembershipPlan
	Message         string
	Success         bool
	Currency        string
	CurrencyWarning string
}

type MembershipPlanEditPage struct {
	User    Session
	Plan    MembershipPlan
	Message string
}

type Membership struct {
	ID              int
	UserID          int
	Username        string
	PlanID          int
	PlanName        string
	StartDate       string
	EndDate         string
	PurchasePrice   float64
	DiscountPercent float64
	Active          bool
}

type MembershipsPage struct {
	User        Session
	Memberships []Membership
	Message     string
	Success     bool
}

func membershipPlansHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := MembershipPlansPage{
		User:     s,
		Currency: baseCurrency,
	}

	if !s.IsAdmin() {
		currency := r.URL.Query().Get("currency")

		switch currency {
		case "EUR", "IDR", "USD":
			page.Currency = currency
		}
	}

	if r.Method == http.MethodPost {
		name := strings.TrimSpace(r.FormValue("name"))
		duration, durationErr := strconv.Atoi(r.FormValue("duration_months"))
		price, priceErr := strconv.ParseFloat(r.FormValue("price"), 64)
		discount, discountErr := strconv.ParseFloat(r.FormValue("discount_percent"), 64)

		switch {
		case name == "" || len([]rune(name)) > 100:
			page.Message = "Invalid plan name."

		case durationErr != nil || duration <= 0 || duration > 2147483647:
			page.Message = "Invalid duration."

		case priceErr != nil || math.IsNaN(price) || price < 0 || price > 99999999.99:
			page.Message = "Invalid price."

		case discountErr != nil || math.IsNaN(discount) || discount < 0 || discount > 100:
			page.Message = "Invalid discount."

		default:
			_, err := db.Exec(`
				INSERT INTO membership_plans
				(name, duration_months, price, discount_percent)
				VALUES (?, ?, ?, ?)
			`, name, duration, price, discount)

			switch {
			case err == nil:
				page.Message = "Membership plan added successfully."
				page.Success = true

			case mysqlErrNo(err) == 1062:
				page.Message = "This plan name already exists."

			default:
				log.Println(err)
				page.Message = "Could not add the membership plan."
			}
		}
	}

	rows, err := db.Query(`
		SELECT id, name, duration_months, price, discount_percent
		FROM membership_plans
		ORDER BY id
	`)

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var p MembershipPlan

		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.DurationMonths,
			&p.Price,
			&p.DiscountPercent,
		); err != nil {
			log.Println(err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		page.Plans = append(page.Plans, p)
	}

	if err := rows.Err(); err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if page.Currency != baseCurrency {
		rate, err := convertCurrency(1, baseCurrency, page.Currency)

		if err != nil {
			log.Println("Currency conversion error:", err)

			page.Currency = baseCurrency
			page.CurrencyWarning = "Currency conversion is temporarily unavailable."
		} else {
			for i := range page.Plans {
				page.Plans[i].Price *= rate
			}
		}
	}

	tpl.ExecuteTemplate(w, "membership_plans.html", page)
}

func membershipPlanEditHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)

	if !ok {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	page := MembershipPlanEditPage{User: s}

	err := db.QueryRow(`
		SELECT id, name, duration_months, price, discount_percent
		FROM membership_plans
		WHERE id = ?
	`, id).Scan(
		&page.Plan.ID,
		&page.Plan.Name,
		&page.Plan.DurationMonths,
		&page.Plan.Price,
		&page.Plan.DiscountPercent,
	)

	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if r.Method == http.MethodPost {
		name := strings.TrimSpace(r.FormValue("name"))
		duration, durationErr := strconv.Atoi(r.FormValue("duration_months"))
		price, priceErr := strconv.ParseFloat(r.FormValue("price"), 64)
		discount, discountErr := strconv.ParseFloat(r.FormValue("discount_percent"), 64)

		switch {
		case name == "" || len([]rune(name)) > 100:
			page.Message = "Invalid plan name."

		case durationErr != nil || duration <= 0 || duration > 2147483647:
			page.Message = "Invalid duration."

		case priceErr != nil || math.IsNaN(price) || price < 0 || price > 99999999.99:
			page.Message = "Invalid price."

		case discountErr != nil || math.IsNaN(discount) || discount < 0 || discount > 100:
			page.Message = "Invalid discount."

		default:
			_, err := db.Exec(`
				UPDATE membership_plans
				SET name = ?, duration_months = ?, price = ?, discount_percent = ?
				WHERE id = ?
			`, name, duration, price, discount, id)

			switch {
			case err == nil:
				http.Redirect(w, r, "/membership-plans", http.StatusSeeOther)
				return

			case mysqlErrNo(err) == 1062:
				page.Message = "This plan name already exists."

			default:
				log.Println(err)
				page.Message = "Could not update the membership plan."
			}
		}
	}

	tpl.ExecuteTemplate(w, "membership_plan_edit.html", page)
}

func membershipPlanDeleteHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)

	if !ok {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	result, err := db.Exec(`
		DELETE FROM membership_plans
		WHERE id = ?
	`, id)

	if err != nil {
		if mysqlErrNo(err) == 1451 {
			http.Error(w, "Cannot delete a plan with existing memberships.", http.StatusConflict)
			return
		}

		log.Println(err)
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

	http.Redirect(w, r, "/membership-plans", http.StatusSeeOther)
}

func membershipsHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := MembershipsPage{User: s}

	query := `
		SELECT m.id, m.user_id, u.username, m.plan_id, p.name,
		DATE_FORMAT(m.start_date, '%Y-%m-%d'),
		DATE_FORMAT(m.end_date, '%Y-%m-%d'),
		m.purchase_price, p.discount_percent,
		(m.start_date <= CURDATE() AND m.end_date > CURDATE())
		FROM memberships m
		JOIN users u ON m.user_id = u.id
		JOIN membership_plans p ON m.plan_id = p.id
	`

	var args []any

	if !s.IsAdmin() {
		query += " WHERE m.user_id = ?"
		args = append(args, s.UserID)
	}

	query += " ORDER BY m.id DESC"

	rows, err := db.Query(query, args...)

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var m Membership

		if err := rows.Scan(
			&m.ID,
			&m.UserID,
			&m.Username,
			&m.PlanID,
			&m.PlanName,
			&m.StartDate,
			&m.EndDate,
			&m.PurchasePrice,
			&m.DiscountPercent,
			&m.Active,
		); err != nil {
			log.Println(err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		page.Memberships = append(page.Memberships, m)
	}

	if err := rows.Err(); err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	tpl.ExecuteTemplate(w, "memberships.html", page)
}

func membershipSubscribeHandler(w http.ResponseWriter, r *http.Request, s Session) {
	if s.Role != "player" {
		http.Error(w, "Players only.", http.StatusForbidden)
		return
	}

	planID, ok := pathID(r)

	if !ok {
		http.Error(w, "Invalid plan ID", http.StatusBadRequest)
		return
	}

	tx, err := db.Begin()

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var userID int

	err = tx.QueryRow(`
		SELECT id
		FROM users
		WHERE id = ? AND role = 'player'
		FOR UPDATE
	`, s.UserID).Scan(&userID)

	if err == sql.ErrNoRows {
		http.Error(w, "Players only.", http.StatusForbidden)
		return
	}

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	var activeCount int

	err = tx.QueryRow(`
		SELECT COUNT(*)
		FROM memberships
		WHERE user_id = ?
		AND start_date <= CURDATE()
		AND end_date > CURDATE()
	`, userID).Scan(&activeCount)

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	if activeCount > 0 {
		http.Error(w, "You already have an active membership.", http.StatusConflict)
		return
	}

	var duration int
	var price float64

	err = tx.QueryRow(`
		SELECT duration_months, price
		FROM membership_plans
		WHERE id = ?
		FOR UPDATE
	`, planID).Scan(&duration, &price)

	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}

	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec(`
		INSERT INTO memberships
		(user_id, plan_id, start_date, end_date, purchase_price)
		VALUES (?, ?, CURDATE(), DATE_ADD(CURDATE(), INTERVAL ? MONTH), ?)
	`, userID, planID, duration, price)

	if err != nil {
		log.Println(err)
		http.Error(w, "Could not create membership.", http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/memberships", http.StatusSeeOther)
}

func membershipTerminateHandler(w http.ResponseWriter, r *http.Request, s Session) {
	id, ok := pathID(r)

	if !ok {
		http.Error(w, "Invalid membership ID", http.StatusBadRequest)
		return
	}

	result, err := db.Exec(`
		UPDATE memberships
		SET end_date = CURDATE()
		WHERE id = ?
		AND start_date <= CURDATE()
		AND end_date > CURDATE()
	`, id)

	if err != nil {
		log.Println(err)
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
		http.Error(w, "Membership not found or already expired.", http.StatusConflict)
		return
	}

	http.Redirect(w, r, "/memberships", http.StatusSeeOther)
}

func getMembershipDiscount(userID int) (float64, error) {
	var discount float64

	err := db.QueryRow(`
		SELECT p.discount_percent
		FROM memberships m
		JOIN membership_plans p ON m.plan_id = p.id
		WHERE m.user_id = ?
		AND m.start_date <= CURDATE()
		AND m.end_date > CURDATE()
		LIMIT 1
	`, userID).Scan(&discount)

	if err == sql.ErrNoRows {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	return discount, nil
}