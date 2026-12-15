package seed

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The seed's own env proves nothing about the server it posts to: the prod
// .env with fake AI_* overrides passes CheckLocal and would seed the
// production Agregado on :8080. So the seed also asks the server, and only a
// server whose /health says dev_safe (DEV_SAFE set and every model route on
// the fake provider) is seeded.
func TestCheckServerSeedsOnlyADevSafeAgregado(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		ok     bool
	}{
		"dev-safe":           {http.StatusOK, `{"status":"ok","dev_safe":true}`, true},
		"production":         {http.StatusOK, `{"status":"ok"}`, false},
		"dev_safe false":     {http.StatusOK, `{"status":"ok","dev_safe":false}`, false},
		"dev_safe as string": {http.StatusOK, `{"status":"ok","dev_safe":"true"}`, false},
		"not json":           {http.StatusOK, `ok`, false},
		"unhealthy":          {http.StatusServiceUnavailable, `{"dev_safe":true}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" {
					http.NotFound(w, r)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			err := CheckServer(srv.Client(), srv.URL)
			if tc.ok && err != nil {
				t.Errorf("CheckServer = %v; want nil", err)
			}
			if !tc.ok && (err == nil || !strings.Contains(err.Error(), "dev-safe")) {
				t.Errorf("CheckServer = %v; want a refusal naming dev-safe", err)
			}
		})
	}
}

func TestCheckServerRefusesWhenNothingListens(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if err := CheckServer(srv.Client(), srv.URL); err == nil {
		t.Error("CheckServer with nothing listening = nil; want an error")
	}
}
