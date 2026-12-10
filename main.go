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

	// Load HTML templates
	var err error
	tpl, err = template.ParseGlob("templates/*.html")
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

	// Logout (requires login and valid CSRF token)
	mux.Handle("POST /logout", requireLogin(
		func(w http.ResponseWriter, r *http.Request, s Session) {
			logoutHandler(w, r)
		},
	))

	// Homepage (requires login)
	mux.Handle("GET /{$}", requireLogin(
		func(w http.ResponseWriter, r *http.Request, s Session) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")

			w.Write([]byte(`
				<!DOCTYPE html>
				<html>
				<head>
					<title>Padel Club</title>
					<link rel="stylesheet" href="/static/css/style.css">
				</head>
				<body>
					<h1>Welcome to Padel Club!</h1>
					<p>Hello, ` + template.HTMLEscapeString(s.Username) + `!</p>
					<form action="/logout" method="POST">
						<input type="hidden" name="csrf" value="` + template.HTMLEscapeString(s.CSRF) + `">
						<button type="submit">Logout</button>
					</form>
				</body>
				</html>
			`))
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
