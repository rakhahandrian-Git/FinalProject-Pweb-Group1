package main

import (
	"log"
	"net/http"
)

type MembershipPlanJSON struct {
	ID              int     `json:"id"`
	Name            string  `json:"name"`
	DurationMonths  int     `json:"duration_months"`
	Price           float64 `json:"price"`
	DiscountPercent float64 `json:"discount_percent"`
	Currency        string  `json:"currency"`
}

func apiMembershipPlansHandler(w http.ResponseWriter, r *http.Request, s Session) {
	rows, err := db.Query(`
		SELECT id, name, duration_months, price, discount_percent
		FROM membership_plans
		ORDER BY id
	`)

	if err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	defer rows.Close()

	plans := []MembershipPlanJSON{}

	for rows.Next() {
		var p MembershipPlanJSON

		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.DurationMonths,
			&p.Price,
			&p.DiscountPercent,
		); err != nil {
			log.Println(err)
			writeError(w, http.StatusInternalServerError, "Server error.")
			return
		}

		p.Currency = baseCurrency

		plans = append(plans, p)
	}

	if err := rows.Err(); err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	writeJSON(w, http.StatusOK, plans)
}

type MembershipJSON struct {
	ID              int     `json:"id"`
	UserID          int     `json:"user_id"`
	Username        string  `json:"username"`
	PlanID          int     `json:"plan_id"`
	PlanName        string  `json:"plan_name"`
	StartDate       string  `json:"start_date"`
	EndDate         string  `json:"end_date"`
	PurchasePrice   float64 `json:"purchase_price"`
	DiscountPercent float64 `json:"discount_percent"`
	Active          bool    `json:"active"`
	Currency        string  `json:"currency"`
}

func apiMembershipsHandler(w http.ResponseWriter, r *http.Request, s Session) {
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
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}
	defer rows.Close()

	memberships := []MembershipJSON{}

	for rows.Next() {
		var m MembershipJSON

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
			writeError(w, http.StatusInternalServerError, "Server error.")
			return
		}

		m.Currency = baseCurrency

		memberships = append(memberships, m)
	}

	if err := rows.Err(); err != nil {
		log.Println(err)
		writeError(w, http.StatusInternalServerError, "Server error.")
		return
	}

	writeJSON(w, http.StatusOK, memberships)
}