package main

import (
	"html/template"
	"log"
	"net/http"
)

var tpl *template.Template

func main() {
	// Connect to database
	connectDB()
	defer db.Close()

	// Load HTML templates with formatting helpers
	var err error
	tpl, err = template.New("").Funcs(template.FuncMap{
		"formatMoney": formatEquipmentMoney,
	}).ParseGlob("templates/*.html")
	if err != nil {
		log.Fatal("Failed to load templates: ", err)
	}

	// Start session cleanup in background
	go cleanupSessions()

	// Create router
	mux := http.NewServeMux()

	// Static files
	mux.Handle("GET /static/", http.StripPrefix(
		"/static/",
		http.FileServer(http.Dir("static")),
	))

	// Authentication routes
	mux.HandleFunc("GET /login", loginHandler)
	mux.HandleFunc("POST /login", loginHandler)
	mux.Handle("GET /users", requireAdmin(usersHandler))
	mux.Handle("POST /users", requireAdmin(usersHandler))

	// Equipment rental management routes
	mux.Handle("GET /equipment", requireLogin(equipmentHandler))
	mux.Handle("POST /equipment", requireAdmin(equipmentHandler))
	mux.Handle("GET /equipment/edit/{id}", requireAdmin(equipmentEditHandler))
	mux.Handle("POST /equipment/edit/{id}", requireAdmin(equipmentEditHandler))
	mux.Handle("POST /equipment/delete/{id}", requireAdmin(equipmentDeleteHandler))

	mux.Handle("GET /rentals", requireLogin(rentalsHandler))
	mux.Handle("POST /rentals", requireLogin(rentalsHandler))
	mux.Handle("POST /rentals/pickup/{id}", requireAdmin(rentalStatusPostHandler("rented")))
	mux.Handle("POST /rentals/return/{id}", requireAdmin(rentalStatusPostHandler("returned")))
	mux.Handle("POST /rentals/cancel/{id}", requireLogin(rentalStatusPostHandler("cancelled")))

	// Secure JSON API routes
	mux.HandleFunc("POST /api/login", apiLoginHandler)
	mux.Handle("GET /api/me", apiRequireLogin(apiMeHandler))
	mux.Handle("POST /api/logout", apiRequireLogin(apiLogoutHandler))

	mux.Handle("GET /api/equipment", apiRequireLogin(apiEquipmentListHandler))
	mux.Handle("GET /api/equipment/holidays", apiRequireLogin(apiEquipmentHolidaysHandler))
	mux.Handle("GET /api/equipment/{id}", apiRequireLogin(apiEquipmentDetailHandler))
	mux.Handle("POST /api/equipment", apiRequireAdmin(apiEquipmentCreateHandler))
	mux.Handle("PUT /api/equipment/{id}", apiRequireAdmin(apiEquipmentUpdateHandler))
	mux.Handle("DELETE /api/equipment/{id}", apiRequireAdmin(apiEquipmentDeleteHandler))

	mux.Handle("GET /api/rentals", apiRequireLogin(apiRentalsListHandler))
	mux.Handle("GET /api/rentals/{id}", apiRequireLogin(apiRentalDetailHandler))
	mux.Handle("POST /api/rentals", apiRequireLogin(apiRentalCreateHandler))
	mux.Handle("PATCH /api/rentals/{id}/status", apiRequireLogin(apiRentalStatusHandler))

	// Logout (requires login and valid CSRF token)
	mux.Handle("POST /logout", requireLogin(
		func(w http.ResponseWriter, r *http.Request, s Session) {
			logoutHandler(w, r)
		},
	))

	// Homepage (requires login)
	mux.Handle("GET /{$}", requireLogin(
    	func(w http.ResponseWriter, r *http.Request, s Session) {
        	tpl.ExecuteTemplate(w, "index.html", s)
   		 },
	))

	// Apply global middleware
	handler := limitBody(securityHeaders(mux))

	// Start server
	server := &http.Server{
		Addr:    ":8080",
		Handler: handler,
	}

	log.Println("Padel Club server running at http://localhost:8080")

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("Server error: ", err)
	}
}
