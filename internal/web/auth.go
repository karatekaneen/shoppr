package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"

	"github.com/karatekaneen/shoppr/internal/store"
)

const (
	sessionCookie      = "shoppr_session"
	oauthCookie        = "shoppr_oauth"
	sessionLifetime    = 90 * 24 * time.Hour
	googleCallbackPath = "/auth/google/callback"
	googleUserInfoURL  = "https://openidconnect.googleapis.com/v1/userinfo"
)

var (
	errNoSession = errors.New("no valid session")
	errForbidden = errors.New("account is not allowed")
)

// GoogleConfig holds the OAuth client registered in Google Cloud Console.
type GoogleConfig struct {
	ClientID     string
	ClientSecret string

	// Endpoint overrides, only used in tests.
	AuthURL     string
	TokenURL    string
	UserInfoURL string
}

type googleAuth struct {
	oauth       *oauth2.Config
	userInfoURL string
}

func newGoogleAuth(cfg GoogleConfig, redirectURL string) *googleAuth {
	endpoint := endpoints.Google
	if cfg.AuthURL != "" {
		endpoint.AuthURL = cfg.AuthURL
	}
	if cfg.TokenURL != "" {
		endpoint.TokenURL = cfg.TokenURL
	}
	userInfoURL := cfg.UserInfoURL
	if userInfoURL == "" {
		userInfoURL = googleUserInfoURL
	}
	return &googleAuth{
		oauth: &oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			Endpoint:     endpoint,
			RedirectURL:  redirectURL,
			Scopes:       []string{"openid", "email", "profile"},
		},
		userInfoURL: userInfoURL,
	}
}

// hashToken returns the value stored in the database for a session token, so
// that a leaked database does not leak usable sessions.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Server) secureCookies() bool { return strings.HasPrefix(s.cfg.BaseURL, "https://") }

// currentUser returns the user of the request's session.
func (s *Server) currentUser(r *http.Request) (store.User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return store.User{}, errNoSession
	}
	u, err := s.store.SessionUser(r.Context(), hashToken(c.Value))
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, errNoSession
	}
	return u, err
}

// startSession signs in the user with the given email.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, email, name string) error {
	u, err := s.store.UpsertUser(r.Context(), store.DefaultHouseholdID, email, name)
	if err != nil {
		return err
	}
	token := rand.Text()
	expires := time.Now().Add(sessionLifetime)
	if err := s.store.CreateSession(r.Context(), hashToken(token), u.ID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	s.log.InfoContext(r.Context(), "user signed in", "user_id", u.ID)
	return nil
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.currentUser(r); err == nil {
		redirect(w, r, "/")
		return nil
	}
	var message string
	switch r.URL.Query().Get("error") {
	case "":
	case "forbidden":
		message = "Kontot har inte behörighet att använda appen."
	default:
		message = "Inloggningen misslyckades. Försök igen."
	}
	return s.render.page(w, http.StatusOK, "login", layoutData{
		Title: "Logga in",
		Page: map[string]any{
			"Google":  s.google != nil,
			"DevUser": s.cfg.DevUserEmail,
			"Error":   message,
		},
	})
}

func (s *Server) devLogin(w http.ResponseWriter, r *http.Request) error {
	if s.cfg.DevUserEmail == "" {
		return store.ErrNotFound
	}
	if err := s.startSession(w, r, s.cfg.DevUserEmail, ""); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.store.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	redirect(w, r, "/login")
	return nil
}

// googleStart redirects to Google's consent screen. The state and PKCE
// verifier are kept in a short-lived cookie until Google redirects back.
func (s *Server) googleStart(w http.ResponseWriter, r *http.Request) error {
	if s.google == nil {
		return store.ErrNotFound
	}
	state := rand.Text()
	verifier := oauth2.GenerateVerifier()
	http.SetCookie(w, &http.Cookie{
		Name:     oauthCookie,
		Value:    state + "." + verifier,
		Path:     "/auth/",
		MaxAge:   int((10 * time.Minute).Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
	url := s.google.oauth.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"))
	http.Redirect(w, r, url, http.StatusFound)
	return nil
}

func (s *Server) googleCallback(w http.ResponseWriter, r *http.Request) error {
	if s.google == nil {
		return store.ErrNotFound
	}
	c, err := r.Cookie(oauthCookie)
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Path: "/auth/", MaxAge: -1, HttpOnly: true, Secure: s.secureCookies()})
	if err != nil {
		redirect(w, r, "/login?error=failed")
		return nil
	}
	state, verifier, _ := strings.Cut(c.Value, ".")
	q := r.URL.Query()
	if q.Get("error") != "" || state == "" ||
		subtle.ConstantTimeCompare([]byte(state), []byte(q.Get("state"))) != 1 {
		redirect(w, r, "/login?error=failed")
		return nil
	}

	token, err := s.google.oauth.Exchange(r.Context(), q.Get("code"), oauth2.VerifierOption(verifier))
	if err != nil {
		s.log.WarnContext(r.Context(), "google token exchange failed", "err", err)
		redirect(w, r, "/login?error=failed")
		return nil
	}
	info, err := s.google.userInfo(r, token)
	if err != nil {
		s.log.WarnContext(r.Context(), "google user info failed", "err", err)
		redirect(w, r, "/login?error=failed")
		return nil
	}
	if !info.EmailVerified || !s.emailAllowed(info.Email) {
		s.log.WarnContext(r.Context(), "sign in denied", "email", info.Email)
		redirect(w, r, "/login?error=forbidden")
		return nil
	}

	if err := s.startSession(w, r, info.Email, info.Name); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
}

type googleUser struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
}

// userInfo fetches the signed in Google account. The access token comes
// straight from Google's token endpoint over TLS, so the response can be
// trusted without verifying the ID token signature.
func (g *googleAuth) userInfo(r *http.Request, token *oauth2.Token) (googleUser, error) {
	client := g.oauth.Client(r.Context(), token)
	resp, err := client.Get(g.userInfoURL)
	if err != nil {
		return googleUser{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return googleUser{}, fmt.Errorf("user info: unexpected status %s", resp.Status)
	}
	var u googleUser
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u); err != nil {
		return googleUser{}, fmt.Errorf("decode user info: %w", err)
	}
	if u.GivenName != "" {
		u.Name = u.GivenName
	}
	return u, nil
}

func (s *Server) emailAllowed(email string) bool {
	return slices.ContainsFunc(s.cfg.AllowedEmails, func(allowed string) bool {
		return strings.EqualFold(strings.TrimSpace(allowed), strings.TrimSpace(email))
	})
}
