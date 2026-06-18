package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type WebAuthnHandler struct {
	db *pgxpool.Pool
	wa *webauthn.WebAuthn
}

func NewWebAuthnHandler(db *pgxpool.Pool, rpDisplayName, rpID, rpOrigin string) (*WebAuthnHandler, error) {
	wa, err := webauthn.New(&webauthn.Config{
		RPDisplayName: rpDisplayName, // e.g. "AttendSync"
		RPID:          rpID,          // e.g. "attendsync.com"
		RPOrigin:      rpOrigin,      // e.g. "https://attendsync.com"
	})
	
	if err != nil {
		return nil, fmt.Errorf("failed to create webauthn: %w", err)
	}

	return &WebAuthnHandler{db: db, wa: wa}, nil
}

// User model for WebAuthn interface
type WAUser struct {
	ID          []byte
	Name        string
	DisplayName string
	Credentials []webauthn.Credential
}

func (u *WAUser) WebAuthnID() []byte {
	return u.ID
}
func (u *WAUser) WebAuthnName() string {
	return u.Name
}
func (u *WAUser) WebAuthnDisplayName() string {
	return u.DisplayName
}
func (u *WAUser) WebAuthnIcon() string {
	return ""
}
func (u *WAUser) WebAuthnCredentials() []webauthn.Credential {
	return u.Credentials
}

// BeginRegistration handles GET /api/auth/webauthn/register/begin
func (wh *WebAuthnHandler) BeginRegistration(w http.ResponseWriter, r *http.Request) {
	// In a real implementation, you'd get the authenticated user from context/session
	// and retrieve them from the DB along with any existing credentials.
	user := &WAUser{
		ID:          []byte("mock-user-id"), 
		Name:        "john.doe@spit.ac.in",
		DisplayName: "John Doe",
	}

	registerOptions := func(credCreationOpts *protocol.PublicKeyCredentialCreationOptions) {
		credCreationOpts.AuthenticatorSelection.AuthenticatorAttachment = protocol.Platform
		credCreationOpts.AuthenticatorSelection.UserVerification = protocol.VerificationRequired
	}

	options, sessionData, err := wh.wa.BeginRegistration(user, registerOptions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Store sessionData in session/Redis with the user ID to verify in FinishRegistration
	_ = sessionData

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(options)
}

// FinishRegistration handles POST /api/auth/webauthn/register/finish
func (wh *WebAuthnHandler) FinishRegistration(w http.ResponseWriter, r *http.Request) {
	// Retrieve user and sessionData from session/Redis here
	user := &WAUser{} 
	var sessionData webauthn.SessionData 

	credential, err := wh.wa.FinishRegistration(user, sessionData, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Save parsed credential to database (webauthn_credentials table)
	_ = credential

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Registration Success"))
}

// BeginLogin handles GET /api/auth/webauthn/login/begin
func (wh *WebAuthnHandler) BeginLogin(w http.ResponseWriter, r *http.Request) {
	// Identify user (e.g. from email/username) and load credentials from DB
	user := &WAUser{} 

	options, sessionData, err := wh.wa.BeginLogin(user)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Store sessionData in session/Redis
	_ = sessionData

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(options)
}

// FinishLogin handles POST /api/auth/webauthn/login/finish
func (wh *WebAuthnHandler) FinishLogin(w http.ResponseWriter, r *http.Request) {
	// Retrieve user and sessionData from session/Redis here
	user := &WAUser{} 
	var sessionData webauthn.SessionData 

	credential, err := wh.wa.FinishLogin(user, sessionData, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Update credential sign count in DB
	_ = credential

	// Issue JWT token to the client
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Login Success"))
}
