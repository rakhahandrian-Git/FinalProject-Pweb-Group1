package main

import (
    "encoding/json"
    "errors"
    "log"
    "net/http"
    "strconv"
)

type MeJSON struct {
    ID        int    `json:"id"`
    Username  string `json:"username"`
    Role      string `json:"role"`
    CSRFToken string `json:"csrf_token"` // API clients send this back in X-CSRF-Token
}

// ---------- JSON helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
    w.Header().Set("Content-Type", "application/json; charset=utf-8")
    w.WriteHeader(status)
    json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
    writeJSON(w, status, map[string]string{"error": msg})
}

// readJSON decodes the request body into dst. It writes the error response
// itself and returns false when the body is unusable.
func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
    dec := json.NewDecoder(r.Body)
    dec.DisallowUnknownFields() // a typo such as "nmae" is an error, not silently ignored
    if err := dec.Decode(dst); err != nil {
        var tooBig *http.MaxBytesError
        if errors.As(err, &tooBig) {
            writeError(w, http.StatusRequestEntityTooLarge, "Request body is too large.") // 413
            return false
        }
        writeError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
        return false
    }

    return true
}

// pathID reads the {id} part of the URL, for example /api/courts/5.
func pathID(r *http.Request) (int, bool) {
    id, err := strconv.Atoi(r.PathValue("id"))
    return id, err == nil && id > 0
}

// ---------- Guards: like requireLogin, but they answer in JSON ----------

func apiRequireLogin(next protectedHandler) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        s, ok := currentSession(r)
        if !ok {
            writeError(w, http.StatusUnauthorized, "Login required.") // 401: who are you?
            return
        }
        if !csrfOK(r, s) {
            writeError(w, http.StatusForbidden, "Invalid or missing CSRF token.")
            return
        }
        next(w, r, s)
    }
}

func apiRequireAdmin(next protectedHandler) http.HandlerFunc {
    return apiRequireLogin(func(w http.ResponseWriter, r *http.Request, s Session) {
        if !s.IsAdmin() {
            writeError(w, http.StatusForbidden, "Admins only.") // 403: known, but not allowed
            return
        }
        next(w, r, s)
    })
}

// ---------- Login ----------

func apiLoginHandler(w http.ResponseWriter, r *http.Request) {
    ip := clientIP(r)
    if wait := loginLimiter.blocked(ip); wait > 0 {
        w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
        writeError(w, http.StatusTooManyRequests, "Too many failed attempts. Try again later.")
        return
    }

    var in struct {
        Username string `json:"username"`
        Password string `json:"password"`
    }
    if !readJSON(w, r, &in) {
        return
    }
    s, ok, err := authenticate(in.Username, in.Password)
    if err != nil {
        log.Println(err)
        writeError(w, http.StatusInternalServerError, "Server error.")
        return
    }
    if !ok {
        loginLimiter.fail(ip)
        writeError(w, http.StatusUnauthorized, "Incorrect username or password.")
        return
    }
    loginLimiter.reset(ip)
    s = startSession(w, s)
    writeJSON(w, http.StatusOK, meOf(s))
}

func meOf(s Session) MeJSON {
    return MeJSON{ID: s.UserID, Username: s.Username, Role: s.Role, CSRFToken: s.CSRF}
}

func apiMeHandler(w http.ResponseWriter, r *http.Request, s Session) {
    writeJSON(w, http.StatusOK, meOf(s))
}

func apiLogoutHandler(w http.ResponseWriter, r *http.Request, s Session) {
    endSession(w, r)
    w.WriteHeader(http.StatusNoContent)
}