package privateapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlyTheSecretIsAllowed(t *testing.T) {
	for _, c := range []struct {
		secret, sent string
		want         bool
	}{{"s3cret", "s3cret", true}, {"s3cret", "wrong", false}, {"s3cret", "", false}, {"", "", false}, {"", "x", false}} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Header.Set("X-Enrichment-Secret", c.sent)
		w := httptest.NewRecorder()
		if got := Allowed(w, r, c.secret); got != c.want || got == (w.Code == http.StatusUnauthorized) {
			t.Errorf("secret %q, sent %q: %v, %d", c.secret, c.sent, got, w.Code)
		}
	}
}
