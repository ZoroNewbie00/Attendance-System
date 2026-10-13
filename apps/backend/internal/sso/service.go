// Package sso implements Single Sign-On via OAuth2 (Microsoft Entra ID / Google Workspace)
// for university institutional logins.
//
// For SPIT specifically, the domain is @spit.ac.in which uses Microsoft Entra ID
// (formerly Azure AD). The flow:
//   1. Frontend redirects to /api/sso/authorize?provider=microsoft
//   2. User logs in at Microsoft → redirected back with ?code=...
//   3. Backend exchanges code for tokens, extracts email, maps to internal user
//   4. Returns AttendSync JWT pair (same as regular login)
package sso

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Provider identifies the SSO provider.
type Provider string

const (
	ProviderMicrosoft Provider = "microsoft" // Microsoft Entra ID / Azure AD
	ProviderGoogle    Provider = "google"    // Google Workspace
)

// Config holds OAuth2 configuration for a provider.
type Config struct {
	Provider     Provider
	ClientID     string
	ClientSecret string
	TenantID     string   // Microsoft-specific (e.g. "spit.ac.in" or tenant UUID)
	RedirectURI  string   // e.g. "https://attendsync.spit.ac.in/api/sso/callback"
	AllowedDomains []string // e.g. ["spit.ac.in"]
}

// UserInfo contains the identity information returned from the OAuth2 provider.
type UserInfo struct {
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
	ProviderSub string // unique sub/oid from the provider
	Provider    Provider
}

// Service handles OAuth2 SSO flows.
type Service struct {
	configs map[Provider]*Config
}

// NewService creates a new SSO service with the given provider configs.
func NewService(configs ...*Config) *Service {
	s := &Service{configs: make(map[Provider]*Config)}
	for _, c := range configs {
		s.configs[c.Provider] = c
	}
	return s
}

// BuildAuthorizationURL returns the OAuth2 authorization URL for the given provider.
// state is a random nonce that the frontend should verify on callback.
func (s *Service) BuildAuthorizationURL(provider Provider, state string) (string, error) {
	cfg, ok := s.configs[provider]
	if !ok {
		return "", fmt.Errorf("sso: provider %q not configured", provider)
	}

	switch provider {
	case ProviderMicrosoft:
		return s.buildMicrosoftURL(cfg, state), nil
	case ProviderGoogle:
		return s.buildGoogleURL(cfg, state), nil
	default:
		return "", fmt.Errorf("sso: unknown provider %q", provider)
	}
}

// ExchangeCode exchanges an OAuth2 authorization code for user identity.
func (s *Service) ExchangeCode(ctx context.Context, provider Provider, code, state string) (*UserInfo, error) {
	cfg, ok := s.configs[provider]
	if !ok {
		return nil, fmt.Errorf("sso: provider %q not configured", provider)
	}

	switch provider {
	case ProviderMicrosoft:
		return s.exchangeMicrosoftCode(ctx, cfg, code)
	case ProviderGoogle:
		return s.exchangeGoogleCode(ctx, cfg, code)
	default:
		return nil, fmt.Errorf("sso: unknown provider %q", provider)
	}
}

// ValidateDomain ensures the user's email domain is on the allowlist.
func (s *Service) ValidateDomain(info *UserInfo, provider Provider) error {
	cfg, ok := s.configs[provider]
	if !ok || len(cfg.AllowedDomains) == 0 {
		return nil
	}
	parts := strings.SplitN(info.Email, "@", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid email address: %s", info.Email)
	}
	domain := strings.ToLower(parts[1])
	for _, allowed := range cfg.AllowedDomains {
		if strings.ToLower(allowed) == domain {
			return nil
		}
	}
	return fmt.Errorf("email domain %q not permitted — only %v accounts can log in",
		domain, cfg.AllowedDomains)
}

// ── Microsoft Entra ID (Azure AD) ─────────────────────────────────

func (s *Service) buildMicrosoftURL(cfg *Config, state string) string {
	tenantID := cfg.TenantID
	if tenantID == "" {
		tenantID = "common"
	}
	base := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/authorize", tenantID)
	params := url.Values{
		"client_id":     {cfg.ClientID},
		"response_type": {"code"},
		"redirect_uri":  {cfg.RedirectURI},
		"response_mode": {"query"},
		"scope":         {"openid profile email User.Read"},
		"state":         {state},
		"prompt":        {"select_account"},
		// Restrict to institutional accounts
		"domain_hint":   {"organizations"},
	}
	return base + "?" + params.Encode()
}

func (s *Service) exchangeMicrosoftCode(ctx context.Context, cfg *Config, code string) (*UserInfo, error) {
	tenantID := cfg.TenantID
	if tenantID == "" {
		tenantID = "common"
	}
	tokenURL := fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", tenantID)

	resp, err := postForm(ctx, tokenURL, url.Values{
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {code},
		"redirect_uri":  {cfg.RedirectURI},
		"grant_type":    {"authorization_code"},
		"scope":         {"openid profile email User.Read"},
	})
	if err != nil {
		return nil, fmt.Errorf("microsoft token exchange: %w", err)
	}

	accessToken, ok := resp["access_token"].(string)
	if !ok || accessToken == "" {
		return nil, fmt.Errorf("microsoft: no access token in response")
	}

	// Call MS Graph API to get user info
	return s.getMicrosoftUserInfo(ctx, accessToken)
}

func (s *Service) getMicrosoftUserInfo(ctx context.Context, accessToken string) (*UserInfo, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET",
		"https://graph.microsoft.com/v1.0/me?$select=id,displayName,givenName,surname,mail,userPrincipalName",
		nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("microsoft graph request: %w", err)
	}
	defer res.Body.Close()

	body, _ := io.ReadAll(res.Body)
	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("parsing microsoft graph response: %w", err)
	}

	email, _ := data["mail"].(string)
	if email == "" {
		email, _ = data["userPrincipalName"].(string)
	}
	if email == "" {
		return nil, fmt.Errorf("microsoft: could not determine user email")
	}

	info := &UserInfo{
		Email:       strings.ToLower(email),
		DisplayName: strField(data, "displayName"),
		FirstName:   strField(data, "givenName"),
		LastName:    strField(data, "surname"),
		ProviderSub: strField(data, "id"),
		Provider:    ProviderMicrosoft,
	}

	slog.Info("sso: microsoft user identified", "email", info.Email, "name", info.DisplayName)
	return info, nil
}

// ── Google Workspace ───────────────────────────────────────────────

func (s *Service) buildGoogleURL(cfg *Config, state string) string {
	params := url.Values{
		"client_id":     {cfg.ClientID},
		"redirect_uri":  {cfg.RedirectURI},
		"response_type": {"code"},
		"scope":         {"openid email profile"},
		"state":         {state},
		"access_type":   {"offline"},
		"prompt":        {"select_account"},
		"hd":            {strings.Join(cfg.AllowedDomains, " ")}, // restrict to hosted domain
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + params.Encode()
}

func (s *Service) exchangeGoogleCode(ctx context.Context, cfg *Config, code string) (*UserInfo, error) {
	resp, err := postForm(ctx, "https://oauth2.googleapis.com/token", url.Values{
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"code":          {code},
		"redirect_uri":  {cfg.RedirectURI},
		"grant_type":    {"authorization_code"},
	})
	if err != nil {
		return nil, fmt.Errorf("google token exchange: %w", err)
	}

	accessToken, ok := resp["access_token"].(string)
	if !ok || accessToken == "" {
		return nil, fmt.Errorf("google: no access token in response")
	}

	return s.getGoogleUserInfo(ctx, accessToken)
}

func (s *Service) getGoogleUserInfo(ctx context.Context, accessToken string) (*UserInfo, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET",
		"https://www.googleapis.com/oauth2/v3/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("google userinfo request: %w", err)
	}
	defer res.Body.Close()

	body, _ := io.ReadAll(res.Body)
	var data map[string]interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("parsing google userinfo: %w", err)
	}

	email, _ := data["email"].(string)
	if email == "" {
		return nil, fmt.Errorf("google: could not determine user email")
	}

	info := &UserInfo{
		Email:       strings.ToLower(email),
		DisplayName: strField(data, "name"),
		FirstName:   strField(data, "given_name"),
		LastName:    strField(data, "family_name"),
		ProviderSub: strField(data, "sub"),
		Provider:    ProviderGoogle,
	}

	slog.Info("sso: google user identified", "email", info.Email, "name", info.DisplayName)
	return info, nil
}

// ── Helpers ────────────────────────────────────────────────────────

func postForm(ctx context.Context, endpoint string, values url.Values) (map[string]interface{}, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint,
		strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	body, _ := io.ReadAll(res.Body)
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parsing token response: %w", err)
	}
	if errMsg, ok := result["error"].(string); ok {
		desc, _ := result["error_description"].(string)
		return nil, fmt.Errorf("oauth2 error %s: %s", errMsg, desc)
	}
	return result, nil
}

func strField(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
