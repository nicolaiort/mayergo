package dashboard

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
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
	Library interface {
		Catalog() ([]syncer.SeriesInfo, error)
		SetUnit(string, int, string) error
		Books(string) ([]syncer.Book, error)
		SetBooks(string, int, map[string]string) error
	}
	Notify   func()
	SyncNow  func()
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
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || strings.ContainsAny(base, "?#") {
		return oauth2.Config{}, errors.New("PUBLIC_URL must be an origin without credentials, path, query or fragment")
	}
	if u.Scheme != "https" {
		ip, _ := netip.ParseAddr(u.Hostname())
		local := strings.EqualFold(u.Hostname(), "localhost") || ip.IsLoopback()
		if u.Scheme != "http" || (!local && !ip.IsPrivate()) {
			return oauth2.Config{}, errors.New("PUBLIC_URL requires HTTPS except on localhost, loopback or private IP addresses")
		}
		if !local {
			slog.Warn("HTTP exposes OAuth callbacks and session cookies to network observers; use HTTPS outside trusted networks")
		}
	}
	if strings.TrimSpace(id) == "" {
		return oauth2.Config{}, errors.New("set ANILIST_CLIENT_ID")
	}
	if strings.TrimSpace(secret) == "" {
		return oauth2.Config{}, errors.New("set ANILIST_CLIENT_SECRET or ANILIST_CLIENT_SECRET_FILE")
	}
	return oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: base + "/oauth/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://anilist.co/api/v2/oauth/authorize", TokenURL: "https://anilist.co/api/v2/oauth/token", AuthStyle: oauth2.AuthStyleInParams}}, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /series", s.home)
	mux.HandleFunc("POST /series", s.saveSeries)
	mux.HandleFunc("POST /sync", s.syncNow)
	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("GET /login/error/{reason}", loginError)
	mux.HandleFunc("GET /oauth/callback", s.callback)
	mux.HandleFunc("POST /logout", s.logout)
	protection := http.NewCrossOriginProtection()
	origin := strings.TrimSuffix(s.OAuth.RedirectURL, "/oauth/callback")
	if origin != "" {
		if err := protection.AddTrustedOrigin(origin); err != nil {
			slog.Warn("Invalid dashboard origin for cross-origin protection", "origin", origin, "error", err)
		}
	}
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slog.Warn("Cross-origin request rejected",
			"method", r.Method,
			"path", r.URL.Path,
			"host", r.Host,
			"origin", r.Header.Get("Origin"),
			"sec_fetch_site", r.Header.Get("Sec-Fetch-Site"),
			"referer", r.Header.Get("Referer"),
		)
		msg := "Rejected cross-origin request."
		if origin != "" {
			msg += " Open the dashboard at " + origin + " and retry."
		}
		msg += " If the problem persists, update your browser or disable extensions that modify Origin or Sec-Fetch-Site headers."
		http.Error(w, msg, http.StatusForbidden)
	}))
	protected := protection.Handler(mux)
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
		signInFailed(w, r, "state")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	token, err := s.OAuth.Exchange(ctx, q.Get("code"))
	if err != nil || !token.Valid() {
		signInFailed(w, r, exchangeFailure(err))
		return
	}
	if err := s.Connect(ctx, token.AccessToken); err != nil {
		switch {
		case errors.Is(err, ErrWrongOwner):
			signInFailed(w, r, "owner")
		case errors.Is(err, ErrOwnerStorage):
			signInFailed(w, r, "database")
		case errors.Is(err, ErrTokenStorage):
			signInFailed(w, r, "storage")
		default:
			signInFailed(w, r, "account")
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session = rand.Text()
	s.expires = time.Now().Add(12 * time.Hour)
	s.cookie(w, "mg_session", s.session, 43200)
	http.Redirect(w, r, "/", http.StatusSeeOther)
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
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (s *Server) syncNow(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	logged := s.authenticated(r)
	s.mu.Unlock()
	if !logged {
		http.Error(w, "Sign in first", http.StatusUnauthorized)
		return
	}
	if !s.Running() {
		s.SyncNow()
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) saveSeries(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	logged := s.authenticated(r)
	s.mu.Unlock()
	if !logged {
		http.Error(w, "Sign in first", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	source := r.PostForm.Get("source")
	target, err := strconv.Atoi(r.PostForm.Get("target"))
	if err != nil || target <= 0 || source == "" {
		http.Error(w, "Invalid series", http.StatusBadRequest)
		return
	}
	redirect := "/series?saved=1"
	if r.PostForm.Get("mode") == "books" {
		units := map[string]string{}
		for name := range r.PostForm {
			if id, ok := strings.CutPrefix(name, "book:"); ok {
				units[id] = r.PostForm.Get(name)
			}
		}
		err = s.Library.SetBooks(source, target, units)
	} else {
		unit := r.PostForm.Get("unit")
		err = s.Library.SetUnit(source, target, unit)
		if unit == "mixed" {
			redirect += "&source=" + url.QueryEscape(source)
		}
	}
	if err != nil {
		http.Error(w, "Could not save. Refresh the series list and try again.", http.StatusConflict)
		return
	}
	s.Notify()
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	logged := s.authenticated(r)
	s.mu.Unlock()
	data := struct {
		Logged, Running, Apply bool
		Interval               time.Duration
		Runs                   []syncer.Report
		Location               *time.Location
		Library, Saved         bool
		Series                 []syncer.SeriesInfo
		Selected               *syncer.SeriesInfo
		Books                  []syncer.Book
	}{Logged: logged, Apply: s.Apply, Interval: s.Interval}
	if logged && r.URL.Path == "/series" {
		data.Library = true
		data.Saved = r.URL.Query().Get("saved") == "1"
		series, err := s.Library.Catalog()
		if err != nil {
			http.Error(w, "Series unavailable", http.StatusInternalServerError)
			return
		}
		data.Series = series
		if source := r.URL.Query().Get("source"); source != "" {
			for _, item := range series {
				if item.Komga == source && item.Unit == "mixed" {
					data.Selected = &item
					break
				}
			}
			if data.Selected == nil {
				http.NotFound(w, r)
				return
			}
			data.Books, err = s.Library.Books(source)
			if err != nil {
				http.Error(w, "Books unavailable", http.StatusInternalServerError)
				return
			}
			if len(data.Books) == 0 && s.Running() {
				w.Header().Set("Refresh", "5")
			}
		}
	} else if logged {
		data.Running = s.Running()
		runs, err := s.Recent()
		if err != nil {
			http.Error(w, "Sync history unavailable", http.StatusInternalServerError)
			return
		}
		data.Location = time.Local
		data.Runs = runs
		if data.Running {
			w.Header().Set("Refresh", "5")
		} else {
			w.Header().Set("Refresh", "60")
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := view.Execute(w, data); err != nil {
		slog.Error("render dashboard", "error", err)
	}
}
