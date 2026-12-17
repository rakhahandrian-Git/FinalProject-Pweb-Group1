package main

import (
	"html/template"
	"log"
	"net/http"
)

var tpl *template.Template

func main() {
	connectDB()
	defer db.Close()

	var err error

	tpl, err = template.New("").Funcs(template.FuncMap{
		"formatIDR": formatIDR,
	}).ParseGlob("templates/*.html")

	if err != nil {
		log.Fatal("Failed to load templates: ", err)
	}

	go cleanupSessions()

	mux := http.NewServeMux()

	// Static files
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	// Authentication routes
	mux.HandleFunc("GET /login", loginHandler)
	mux.HandleFunc("POST /login", loginHandler)

	mux.Handle("POST /logout", requireLogin(
		func(w http.ResponseWriter, r *http.Request, s Session) {
			logoutHandler(w, r)
		},
	))

	// User management routes
	mux.Handle("GET /users", requireAdmin(usersHandler))
	mux.Handle("POST /users", requireAdmin(usersHandler))

	// Court management routes
	mux.Handle("GET /courts", requireLogin(courtsHandler))
	mux.Handle("POST /courts", requireAdmin(courtsHandler))

	// Court availability route
	mux.Handle(
		"GET /courts/{id}/availability",
		requireLogin(courtAvailabilityHandler),
	)

	// Court weather route
	mux.Handle(
		"GET /courts/{id}/weather",
		requireLogin(courtWeatherHandler),
	)

	// Customer booking routes
	mux.Handle(
		"POST /bookings",
		requireLogin(createBookingHandler),
	)

	mux.Handle(
		"GET /my-bookings",
		requireLogin(myBookingsHandler),
	)

	mux.Handle(
		"POST /bookings/{id}/cancel",
		requireLogin(cancelBookingHandler),
	)

	// Admin booking management routes
	mux.Handle(
		"GET /admin/bookings",
		requireAdmin(adminBookingsHandler),
	)

	mux.Handle(
		"POST /admin/bookings/{id}/cancel",
		requireAdmin(adminCancelBookingHandler),
	)

	// Court edit routes
	mux.Handle(
		"GET /courts/{id}/edit",
		requireAdmin(courtEditHandler),
	)

	mux.Handle(
		"POST /courts/{id}/edit",
		requireAdmin(courtEditHandler),
	)

	// Court delete route
	mux.Handle(
		"POST /courts/{id}/delete",
		requireAdmin(courtDeleteHandler),
	)

	// Membership plan routes
	mux.Handle("GET /membership-plans", requireLogin(membershipPlansHandler))
	mux.Handle("POST /membership-plans", requireAdmin(membershipPlansHandler))

	mux.Handle("GET /membership-plans/edit/{id}", requireAdmin(membershipPlanEditHandler))
	mux.Handle("POST /membership-plans/edit/{id}", requireAdmin(membershipPlanEditHandler))
	mux.Handle("POST /membership-plans/delete/{id}", requireAdmin(membershipPlanDeleteHandler))

	// Membership routes
	mux.Handle("GET /memberships", requireLogin(membershipsHandler))
	mux.Handle("POST /memberships/subscribe/{id}", requireLogin(membershipSubscribeHandler))
	mux.Handle("POST /memberships/terminate/{id}", requireAdmin(membershipTerminateHandler))

	// Internal JSON API routes - Court Booking
	mux.Handle(
		"GET /api/courts",
		apiRequireLogin(apiCourtsHandler),
	)

	mux.Handle(
		"GET /api/bookings",
		apiRequireLogin(apiBookingsHandler),
	)

	// Internal JSON API routes - Membership
	mux.Handle("GET /api/membership-plans", apiRequireLogin(apiMembershipPlansHandler))
	mux.Handle("GET /api/memberships", apiRequireLogin(apiMembershipsHandler))

	// Homepage
	mux.Handle("GET /{$}", requireLogin(
		func(w http.ResponseWriter, r *http.Request, s Session) {
			tpl.ExecuteTemplate(w, "index.html", s)
		},
	))

	handler := limitBody(securityHeaders(mux))

	server := &http.Server{
		Addr:    ":8080",
		Handler: handler,
	}

	log.Println("Padel Club server running at http://localhost:8080")

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("Server error: ", err)
	}
}
