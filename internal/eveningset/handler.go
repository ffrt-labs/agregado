package eveningset

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// Handler lets n8n ask about the notification on the private API, behind the
// same shared secret as the other /api/private endpoints.
type Handler struct {
	secret   string
	notifier *Notifier
	now      func() time.Time
}

// NewHandler makes a Handler. now is the clock, time.Now when nil.
func NewHandler(secret string, notifier *Notifier, now func() time.Time) *Handler {
	if now == nil {
		now = time.Now
	}
	return &Handler{secret: secret, notifier: notifier, now: now}
}

func (h *Handler) authorized(w http.ResponseWriter, r *http.Request) bool {
	if h.secret == "" || r.Header.Get("X-Enrichment-Secret") != h.secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// Claim answers with the Notification: whether to send one now. It is a POST
// because a yes is given once an evening.
func (h *Handler) Claim(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r) {
		return
	}
	notification, err := h.notifier.Claim(r.Context(), h.now())
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.EveningNotificationFailed, Msg: "decide on the evening notification failed", Err: err}, "component", "eveningset")
		if errors.Is(err, ErrUnavailable) {
			http.Error(w, ErrUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "the evening notification could not be decided on", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(notification)
}

// Sent records that the evening's notification went out. It can be repeated.
func (h *Handler) Sent(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r) {
		return
	}
	evening, err := time.Parse(time.DateOnly, chi.URLParam(r, "evening"))
	if err != nil {
		http.Error(w, "invalid evening", http.StatusBadRequest)
		return
	}
	err = h.notifier.Sent(r.Context(), evening, h.now())
	switch {
	case errors.Is(err, ErrNotClaimed):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.EveningNotificationFailed, Msg: "record the evening notification failed", Err: err}, "component", "eveningset")
		http.Error(w, "the evening notification could not be recorded", http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
