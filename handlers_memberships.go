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
	User  Session
	Plans []MembershipPlan
	Message string
	Success bool
}

type MembershipPlanEditPage struct {
	User    Session
	Plan    MembershipPlan
	Message string
}

func membershipPlansHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := MembershipPlansPage{User: s}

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