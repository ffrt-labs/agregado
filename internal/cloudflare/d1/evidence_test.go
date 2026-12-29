package d1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

func TestARefusalsCauseComesFromItsStatus(t *testing.T) {
	for status, want := range map[int]string{
		http.StatusBadGateway: "dependency", http.StatusForbidden: "dependency", // the token lacks D1 Edit
		http.StatusBadRequest: "unknown",
	} {
		for _, body := range []string{`{"success":false,"errors":[{"code":7500,"message":"x"}]}`, `<html>`} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				w.Write([]byte(body))
			}))
			_, err := New(Options{BaseURL: server.URL}).Exec(context.Background(), "SELECT 1")
			server.Close()
			log := evidencetest.Capture(t)
			evidence.Error(context.Background(), evidence.Failure{Code: evidence.NewslettersLoadFailed, Err: err})
			if r := log.OneError(); r.Cause != want {
				t.Errorf("%d %s: cause = %s, want %s", status, body, r.Cause, want)
			}
		}
	}
}
