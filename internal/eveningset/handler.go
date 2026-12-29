package eveningset

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/privateapi"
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

// Claim answers with the Notification: whether to send one now. It is a POST
// because a yes is given once an evening. Every poll, whatever the answer, also
// has a few Bookmarks matched to the Goals (Service.MatchMore), after the answer
// is known and without waiting: the model can be slow.
func (h *Handler) Claim(w http.ResponseWriter, r *http.Request) {
	if !privateapi.Allowed(w, r, h.secret) {
		return
	}
	now := h.now()
	notification, err := h.notifier.Claim(r.Context(), now)
	h.notifier.service.MatchMore(r.Context(), now)
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.EveningNotificationFailed, Msg: "decide on the evening notification failed", Err: err}, "component", "eveningset")
		http.Error(w, "the evening notification could not be decided on", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(notification)
}

// Sent records that the evening's notification went out. It can be repeated.
func (h *Handler) Sent(w http.ResponseWriter, r *http.Request) {
	if !privateapi.Allowed(w, r, h.secret) {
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
