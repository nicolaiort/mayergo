package dashboard

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"golang.org/x/oauth2"
)

var (
	ErrWrongOwner   = errors.New("wrong AniList account")
	ErrOwnerStorage = errors.New("cannot access owner database")
	ErrTokenStorage = errors.New("cannot store AniList token")
)

var loginFailures = map[string]string{
	"state":    "The sign-in request is invalid or expired. Start again from the dashboard using PUBLIC_URL.",
	"client":   "AniList rejected the OAuth client. Check the client ID and secret in the running container.",
	"grant":    "AniList rejected the authorization code. Check the registered redirect URL and start a fresh sign-in.",
	"network":  "Cannot reach the AniList token endpoint. Check connectivity to anilist.co from the container.",
	"exchange": "AniList token exchange failed. Check the OAuth client settings and try again.",
	"account":  "Could not verify the AniList account. Check connectivity to graphql.anilist.co from the container.",
	"owner":    "Sign in with the AniList account that originally set up mayergo.",
	"database": "Cannot access the account database. Check the data volume and SQLite permissions.",
	"storage":  "Cannot save the AniList token. Check write permissions on the data directory.",
}

// Provider errors can contain credentials. Only expose known categories and status codes.
func exchangeFailure(err error) string {
	var response *oauth2.RetrieveError
	var transport *url.Error
	switch {
	case errors.As(err, &response):
		if response.Response != nil {
			slog.Warn("AniList token endpoint rejected request", "status", response.Response.StatusCode)
		}
		switch response.ErrorCode {
		case "invalid_client", "unauthorized_client":
			return "client"
		case "invalid_grant":
			return "grant"
		}
	case errors.As(err, &transport), errors.Is(err, context.DeadlineExceeded):
		return "network"
	}
	return "exchange"
}

func signInFailed(w http.ResponseWriter, r *http.Request, reason string) {
	slog.Warn("AniList sign-in failed", "reason", reason)
	// Remove the one-time authorization code from the address bar on failure too.
	http.Redirect(w, r, "/login/error/"+reason, http.StatusSeeOther)
}

func loginError(w http.ResponseWriter, r *http.Request) {
	message, ok := loginFailures[r.PathValue("reason")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.Error(w, message, http.StatusForbidden)
}
