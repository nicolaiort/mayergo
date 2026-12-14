package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mayergo/internal/history"
	"mayergo/internal/syncer"
)

func TestLANCallback(t *testing.T) {
	cfg, err := OAuthConfig("http://10.1.1.40:8099", "1", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RedirectURL != "http://10.1.1.40:8099/oauth/callback" {
		t.Fatal(cfg.RedirectURL)
	}
}

func TestOAuthConfigValidation(t *testing.T) {
	for _, base := range []string{"http://localhost:8099", "http://127.0.0.1:8099", "http://[::1]:8099", "http://192.168.1.1", "http://172.16.0.1", "https://example.org"} {
		if _, err := OAuthConfig(base, "1", t.Name()); err != nil {
			t.Errorf("%s: %v", base, err)
		}
	}
	for _, base := range []string{"http://example.org", "http://8.8.8.8", "http://10.1.1.40.example.org", "http://172.32.0.1", "http://10.1.1.40/path", "http://user@10.1.1.40", "ftp://10.1.1.40"} {
		if _, err := OAuthConfig(base, "1", t.Name()); err == nil || !strings.Contains(err.Error(), "PUBLIC_URL") {
			t.Errorf("%s: expected PUBLIC_URL error, got %v", base, err)
		}
	}
	if _, err := OAuthConfig("https://example.org", "", t.Name()); err == nil || !strings.Contains(err.Error(), "ANILIST_CLIENT_ID") {
		t.Fatalf("expected client ID error, got %v", err)
	}
	if _, err := OAuthConfig("https://example.org", "1", ""); err == nil || !strings.Contains(err.Error(), "ANILIST_CLIENT_SECRET") {
		t.Fatalf("expected client secret error, got %v", err)
	}
}

func TestCallbackFailure(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.FormValue("code") == "rejected" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":"invalid_client","error_description":"sensitive provider response"}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"access_token":"sensitive response"}`)
	}))
	defer provider.Close()
	cfg, err := OAuthConfig("http://10.1.1.40:8099", "1", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint.TokenURL = provider.URL
	s := Server{OAuth: cfg, Connect: func(context.Context, string) error { return errors.New("sensitive failure") }}
	h := s.Handler()
	for code, want := range map[string]string{"rejected": "client", "accepted": "account"} {
		r := httptest.NewRequest("GET", "/oauth/callback?state=test&code="+code, nil)
		r.AddCookie(&http.Cookie{Name: "mg_state", Value: "test"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login/error/"+want || s.session != "" {
			t.Errorf("%s: %d %s", code, w.Code, w.Body.String())
		}
	}
}

func TestLogin(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":%q}`, r.FormValue("code"))
	}))
	defer provider.Close()
	cfg, err := OAuthConfig("https://example.org", "1", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Endpoint.TokenURL = provider.URL
	s := Server{OAuth: cfg, Running: func() bool { return false }, Connect: func(ctx context.Context, v string) error {
		if v != "owner" {
			return ErrWrongOwner
		}
		return nil
	}, Recent: func() ([]syncer.Report, error) {
		return []syncer.Report{{Items: []syncer.Item{{Title: "Secret <title>"}}}}, nil
	}}
	h := s.Handler()
	started := 0
	s.SyncNow = func() { started++ }
	request := func(method, path string, c *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if request("POST", "/sync", nil).Code != 401 || started != 0 {
		t.Fatal("anonymous sync")
	}
	if strings.Contains(request("GET", "/", nil).Body.String(), "Secret") {
		t.Fatal("anonymous access")
	}
	login := request("GET", "/login", nil).Result()
	state := login.Cookies()[0]
	redirect, _ := login.Location()
	if redirect.Query().Get("state") != state.Value || !state.Secure || !state.HttpOnly {
		t.Fatal("invalid state")
	}
	cb := "/oauth/callback?state=" + state.Value + "&code="
	if request("GET", cb+"owner", nil).Header().Get("Location") != "/login/error/state" || request("GET", cb+"other", state).Header().Get("Location") != "/login/error/owner" {
		t.Fatal("unexpected login")
	}
	result := request("GET", cb+"owner", state).Result()
	if result.StatusCode != 303 {
		t.Fatal(result.StatusCode)
	}
	session := result.Cookies()[1]
	if request("POST", "/sync", session).Code != 303 || started != 1 {
		t.Fatal("manual sync failed")
	}
	s.Running = func() bool { return true }
	request("POST", "/sync", session)
	if started != 1 {
		t.Fatal("overlapping sync")
	}
	if body := request("GET", "/", session).Body.String(); !strings.Contains(body, "Secret &lt;title&gt;") {
		t.Fatal(body)
	}
	request("POST", "/logout", session)
	if strings.Contains(request("GET", "/", session).Body.String(), "Secret") {
		t.Fatal("session still valid")
	}
}

func TestCrossOriginProtection(t *testing.T) {
	cfg, err := OAuthConfig("http://10.1.1.40:8099", "1", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	s := Server{OAuth: cfg}
	h := s.Handler()
	post := func(host, origin, fetchSite string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+host+"/series", nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	// Same-origin POST passes the CSRF check and reaches the auth check.
	if w := post("10.1.1.40:8099", "http://10.1.1.40:8099", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("same-origin POST: got %d, want 401", w.Code)
	}
	if w := post("10.1.1.40:8099", "", "same-origin"); w.Code != http.StatusUnauthorized {
		t.Errorf("same-origin fetch-site POST: got %d, want 401", w.Code)
	}
	// Trusted PUBLIC_URL origin passes even when the Host differs (proxy).
	if w := post("internal:8080", "http://10.1.1.40:8099", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("trusted-origin POST: got %d, want 401", w.Code)
	}
	// Foreign origin is rejected with a hint, without leaking headers.
	w := post("10.1.1.40:8099", "http://evil.example", "")
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "http://10.1.1.40:8099") {
		t.Errorf("foreign-origin POST: got %d %q", w.Code, w.Body.String())
	}
	// Safe methods never trigger the CSRF check.
	r := httptest.NewRequest("GET", "http://10.1.1.40:8099/series", nil)
	r.Host = "10.1.1.40:8099"
	r.Header.Set("Origin", "http://evil.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code == http.StatusForbidden {
		t.Errorf("GET with foreign origin: got %d", w.Code)
	}
}

func TestHistoryTimeZone(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = old })
	s := Server{session: "test", expires: time.Now().Add(time.Hour), Running: func() bool { return false }, Recent: func() ([]syncer.Report, error) {
		return []syncer.Report{
			{Started: time.Date(2026, 7, 1, 23, 0, 0, 0, time.UTC)},
			{Started: time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)},
		}, nil
	}}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: "mg_session", Value: "test"})
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	for _, want := range []string{"History · Europe/Berlin", "2026-07-02 · 01:00:00 CEST", "2026-01-02 · 00:00:00 CET"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestSeriesSettings(t *testing.T) {
	db, err := history.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows := []syncer.SeriesInfo{{Komga: "s", ID: 42, Title: "Example"}}
	if err := db.Reconcile("host", rows); err != nil {
		t.Fatal(err)
	}
	notifications := 0
	s := Server{Library: db, session: "test", expires: time.Now().Add(time.Hour), Notify: func() { notifications++ }}
	h := s.Handler()
	request := func(method, path, body string, logged bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if logged {
			r.AddCookie(&http.Cookie{Name: "mg_session", Value: "test"})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const form = "source=s&target=42&unit=mixed"
	if request("POST", "/series", form, false).Code != 401 {
		t.Fatal("anonymous settings change")
	}
	if request("POST", "/series", form, true).Code != 303 {
		t.Fatal("save failed")
	}
	if body := request("GET", "/series", "", true).Body.String(); !strings.Contains(body, "Manage books") {
		t.Fatal(body)
	}
	if err := db.Reconcile("host", rows); err != nil {
		t.Fatal(err)
	}
	if err := db.Classify(rows[0], []syncer.Book{{ID: "a", Title: "Ambiguous", Number: "1"}}); err != nil {
		t.Fatal(err)
	}
	if body := request("GET", "/series?source=s", "", true).Body.String(); !strings.Contains(body, "Ambiguous") {
		t.Fatal(body)
	}
	if request("POST", "/series", "source=s&target=42&mode=books&book:a=volume", true).Code != 303 {
		t.Fatal("book save failed")
	}
	books, err := db.Books("s")
	if err != nil || len(books) != 1 || books[0].Unit != "volume" || notifications != 2 {
		t.Fatal(books, err)
	}
}
