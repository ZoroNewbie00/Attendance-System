package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type SSOHandler struct {
	db *pgxpool.Pool
}

func NewSSOHandler(db *pgxpool.Pool) *SSOHandler {
	return &SSOHandler{db: db}
}

// GoogleLogin redirects the user to the Google OAuth2 consent screen
func (h *SSOHandler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	// In a real implementation setup oauth2 component
	// url := googleOauthConfig.AuthCodeURL("state-token")
	// http.Redirect(w, r, url, http.StatusTemporaryRedirect)
	w.WriteHeader(http.StatusNotImplemented)
	w.Write([]byte("Google OAuth redirection not implemented fully yet"))
}

// GoogleCallback handles the response from Google
func (h *SSOHandler) GoogleCallback(w http.ResponseWriter, r *http.Request) {
	// Real implementation would exchange code for token:
	// token, err := googleOauthConfig.Exchange(context.Background(), r.FormValue("code"))
	// And then fetch user info from https://www.googleapis.com/oauth2/v2/userinfo
	
	// Mock student payload for demonstration
	mockGoogleUser := struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	}{
		ID:    "google-auth-id-1234",
		Email: "student.name@spit.ac.in",
		Name:  "Student Name",
	}

	// 🛡️ Enterprise Restriction: Only allow @spit.ac.in emails
	if !strings.HasSuffix(mockGoogleUser.Email, "@spit.ac.in") {
		http.Error(w, "Unauthorized: Only @spit.ac.in organization emails are allowed.", http.StatusForbidden)
		return
	}

	ctx := context.Background()

	// Find or Create User by SSO Identity
	var userID string
	err := h.db.QueryRow(ctx, `
		SELECT user_id FROM sso_identities WHERE provider = 'GOOGLE' AND provider_id = $1
	`, mockGoogleUser.ID).Scan(&userID)

	if err != nil {
		// Does this email exist as a regular user? Let's assume user account logic happens here
		// For now we just insert raw representation (in real flow we'd check users table by email first)

		// Create user (Mock)
		err = h.db.QueryRow(ctx, `
			INSERT INTO users (email, name, role) VALUES ($1, $2, 'STUDENT') RETURNING id
		`, mockGoogleUser.Email, mockGoogleUser.Name).Scan(&userID)
		if err != nil {
			http.Error(w, "Failed to create user", http.StatusInternalServerError)
			return
		}

		// Link SSO Identity
		_, err = h.db.Exec(ctx, `
			INSERT INTO sso_identities (user_id, provider, provider_id, email)
			VALUES ($1, 'GOOGLE', $2, $3)
		`, userID, mockGoogleUser.ID, mockGoogleUser.Email)
		if err != nil {
			http.Error(w, "Failed to link SSO identity", http.StatusInternalServerError)
			return
		}
	}

	// Generate standard AttendSync JWT for the app session
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "Logged in via Google Workspace for %s", mockGoogleUser.Email)
}
