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

	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	mux.HandleFunc("GET /login", loginHandler)
	mux.HandleFunc("POST /login", loginHandler)

	mux.Handle("GET /users", requireAdmin(usersHandler))
	mux.Handle("POST /users", requireAdmin(usersHandler))

	mux.Handle("GET /membership-plans", requireLogin(membershipPlansHandler))
	mux.Handle("POST /membership-plans", requireAdmin(membershipPlansHandler))

	mux.Handle("GET /membership-plans/edit/{id}", requireAdmin(membershipPlanEditHandler))
	mux.Handle("POST /membership-plans/edit/{id}", requireAdmin(membershipPlanEditHandler))
	mux.Handle("POST /membership-plans/delete/{id}", requireAdmin(membershipPlanDeleteHandler))

	mux.Handle("GET /memberships", requireLogin(membershipsHandler))
	mux.Handle("POST /memberships/subscribe/{id}", requireLogin(membershipSubscribeHandler))
	mux.Handle("POST /memberships/terminate/{id}", requireAdmin(membershipTerminateHandler))

	mux.Handle("GET /api/membership-plans", apiRequireLogin(apiMembershipPlansHandler))
	mux.Handle("GET /api/memberships", apiRequireLogin(apiMembershipsHandler))

	mux.Handle("POST /logout", requireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		logoutHandler(w, r)
	}))

	mux.Handle("GET /{$}", requireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
		tpl.ExecuteTemplate(w, "index.html", s)
	}))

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