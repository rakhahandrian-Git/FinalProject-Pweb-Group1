package main

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strconv"

	"golang.org/x/crypto/bcrypt"
)

type LoginPage struct {
	Error     string
	CSRFToken string
}

const loginCSRFName = "padel_login_csrf"

// newLoginCSRFToken generates a random token for the login form.
func newLoginCSRFToken() (string, error) {
	b := make([]byte, 32)

	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return hex.EncodeToString(b), nil
}

// setLoginCSRF creates a CSRF token and stores it in a cookie.
func setLoginCSRF(w http.ResponseWriter) (string, error) {
	token, err := newLoginCSRFToken()
	if err != nil {
		return "", err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     loginCSRFName,
		Value:    token,
		Path:     "/login",
		HttpOnly: true,
		Secure:   secureCookies,
		SameSite: http.SameSiteLaxMode,
	})

	return token, nil
}

// validLoginCSRF checks the submitted login CSRF token.
func validLoginCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(loginCSRFName)
	if err != nil {
		return false
	}

	token := r.PostFormValue("csrf")

	return token != "" &&
		subtle.ConstantTimeCompare(
			[]byte(token),
			[]byte(cookie.Value),
		) == 1
}

// authenticate checks a username and password against the users table.
// ok=false with err=nil means "wrong username or password".
func authenticate(username, password string) (s Session, ok bool, err error) {
	var hash string

	err = db.QueryRow(
		"SELECT id, username, password_hash, role FROM users WHERE username = ?",
		username,
	).Scan(&s.UserID, &s.Username, &hash, &s.Role)

	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}

	if err != nil {
		return Session{}, false, err
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return Session{}, false, nil
	}

	return s, true, nil
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	// Already logged in? Go straight to the homepage.
	if _, ok := currentSession(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	page := LoginPage{}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form submission", http.StatusBadRequest)
			return
		}

		if !validLoginCSRF(r) {
			http.Error(w, "403 - Invalid or missing CSRF token.", http.StatusForbidden)
			return
		}

		ip := clientIP(r)

		if wait := loginLimiter.blocked(ip); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))

			page.Error = "Too many failed attempts. Please wait a minute and try again."
			page.CSRFToken = r.PostFormValue("csrf")

			tpl.ExecuteTemplate(w, "login.html", page)
			return
		}

		s, ok, err := authenticate(
			r.FormValue("username"),
			r.FormValue("password"),
		)

		if err != nil {
			log.Println(err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		if ok {
			loginLimiter.reset(ip)

			http.SetCookie(w, &http.Cookie{
				Name:     loginCSRFName,
				Value:    "",
				Path:     "/login",
				MaxAge:   -1,
				HttpOnly: true,
				Secure:   secureCookies,
				SameSite: http.SameSiteLaxMode,
			})

			startSession(w, s)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		loginLimiter.fail(ip)

		page.Error = "Incorrect username or password."
		page.CSRFToken = r.PostFormValue("csrf")

		tpl.ExecuteTemplate(w, "login.html", page)
		return
	}

	// Generate a new CSRF token when displaying the login page.
	token, err := setLoginCSRF(w)
	if err != nil {
		log.Println(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	page.CSRFToken = token
	tpl.ExecuteTemplate(w, "login.html", page)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	endSession(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
