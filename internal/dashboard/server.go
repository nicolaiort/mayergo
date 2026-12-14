package dashboard

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"mayergo/internal/syncer"
)

//go:embed index.html
var page string
var view = template.Must(template.New("dashboard").Parse(page))

type Server struct {
	OAuth    oauth2.Config
	Recent   func() ([]syncer.Report, error)
	Connect  func(context.Context, string) error
	Running  func() bool
	Apply    bool
	Interval time.Duration
	mu       sync.Mutex
	session  string
	expires  time.Time
}

func OAuthConfig(base, id, secret string) (oauth2.Config, error) {
	base = strings.TrimSuffix(base, "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(base, "?#") || id == "" || secret == "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
		return oauth2.Config{}, errors.New("check PUBLIC_URL and AniList OAuth configuration")
	}
	return oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: base + "/oauth/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://anilist.co/api/v2/oauth/authorize", TokenURL: "https://anilist.co/api/v2/oauth/token", AuthStyle: oauth2.AuthStyleInParams}}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("GET /oauth/callback", s.callback)
	mux.HandleFunc("POST /logout", s.logout)
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		protected.ServeHTTP(w, r)
	})
}

func (s *Server) cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: seconds, HttpOnly: true, Secure: strings.HasPrefix(s.OAuth.RedirectURL, "https:"), SameSite: http.SameSiteLaxMode})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	state := rand.Text()
	s.cookie(w, "mg_state", state, 600)
	http.Redirect(w, r, s.OAuth.AuthCodeURL(state), http.StatusFound)
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("mg_state")
	s.cookie(w, "mg_state", "", -1)
	q := r.URL.Query()
	if err != nil || cookie.Value == "" || cookie.Value != q.Get("state") || q.Get("code") == "" {
		http.Error(w, "Ungültige Anmeldung. Bitte erneut anmelden.", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	token, err := s.OAuth.Exchange(ctx, q.Get("code"))
	if err != nil || !token.Valid() || s.Connect(ctx, token.AccessToken) != nil {
		http.Error(w, "Anmeldung fehlgeschlagen. AniList-Konto und Konfiguration prüfen.", 403)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session = rand.Text()
	s.expires = time.Now().Add(12 * time.Hour)
	s.cookie(w, "mg_session", s.session, 43200)
	http.Redirect(w, r, "/", 303)
}

func (s *Server) authenticated(r *http.Request) bool {
	c, err := r.Cookie("mg_session")
	return err == nil && c.Value == s.session && time.Now().Before(s.expires)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.authenticated(r) {
		s.expires = time.Time{}
		s.session = ""
	}
	s.cookie(w, "mg_session", "", -1)
	http.Redirect(w, r, "/", 303)
}
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	logged := s.authenticated(r)
	s.mu.Unlock()
	data := struct {
		Logged, Running, Apply bool
		Interval               time.Duration
		Runs                   []syncer.Report
	}{Logged: logged, Apply: s.Apply, Interval: s.Interval}
	if logged {
		data.Running = s.Running()
		runs, err := s.Recent()
		if err != nil {
			http.Error(w, "Verlauf nicht verfügbar", 500)
			return
		}
		data.Runs = runs
		if data.Running {
			w.Header().Set("Refresh", "5")
		} else {
			w.Header().Set("Refresh", "60")
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	view.Execute(w, data)
}
