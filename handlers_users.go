package main

import (
	"log"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type UserRow struct {
	ID       int
	Username string
	Email    string
	Role     string
}

type UsersPage struct {
	User    Session
	Users   []UserRow
	Message string
	Success bool
}

func usersHandler(w http.ResponseWriter, r *http.Request, s Session) {
	page := UsersPage{
		User:  s,
		Users: []UserRow{},
	}

	if r.Method == http.MethodPost {
		username := strings.TrimSpace(r.FormValue("username"))
		email := strings.TrimSpace(r.FormValue("email"))
		password := r.FormValue("password")
		role := r.FormValue("role")

		switch {
		case username == "":
			page.Message = "Username is required."

		case utf8.RuneCountInString(username) > 100:
			page.Message = "Username must not exceed 100 characters."

		case email == "":
			page.Message = "Email is required."

		case utf8.RuneCountInString(email) > 150:
			page.Message = "Email must not exceed 150 characters."

		case !validEmail(email):
			page.Message = "Please enter a valid email address."

		case utf8.RuneCountInString(password) < 6:
			page.Message = "Password must be at least 6 characters."

		case len(password) > 72:
			page.Message = "Password must not exceed 72 bytes."

		case role != "admin" && role != "player":
			page.Message = "Invalid role."

		default:
			// Hash the password before storing it.
			hash, err := bcrypt.GenerateFromPassword(
				[]byte(password),
				bcrypt.DefaultCost,
			)

			if err != nil {
				log.Println("Failed to hash password:", err)
				page.Message = "Could not process the password."
			} else {
				// Insert the user using a prepared SQL statement.
				_, err = db.Exec(
					`INSERT INTO users
					(username, email, password_hash, role)
					VALUES (?, ?, ?, ?)`,
					username,
					email,
					string(hash),
					role,
				)

				switch {
				case err == nil:
					page.Message = "User added successfully."
					page.Success = true

				case mysqlErrNo(err) == 1062:
					page.Message = "Username or email is already taken."

				default:
					log.Println("Failed to create user:", err)
					page.Message = "Could not add the user."
				}
			}
		}
	}

	// Retrieve users without exposing their password hashes.
	rows, err := db.Query(
		`SELECT id, username, email, role
		FROM users
		ORDER BY id`,
	)

	if err != nil {
		log.Println("Failed to retrieve users:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var u UserRow

		if err := rows.Scan(
			&u.ID,
			&u.Username,
			&u.Email,
			&u.Role,
		); err != nil {
			log.Println("Failed to scan user:", err)
			http.Error(w, "Server error", http.StatusInternalServerError)
			return
		}

		page.Users = append(page.Users, u)
	}

	if err := rows.Err(); err != nil {
		log.Println("Failed while reading users:", err)
		http.Error(w, "Server error", http.StatusInternalServerError)
		return
	}

	// Render the users page.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tpl.ExecuteTemplate(w, "users.html", page); err != nil {
		log.Println("Failed to render users page:", err)
	}
}

// validEmail checks whether the supplied value is a valid email address.
func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)

	return err == nil && parsed.Address == email
}
