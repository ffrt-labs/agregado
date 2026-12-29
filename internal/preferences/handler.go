package preferences

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// maxRequestBytes leaves room above MaxBytes so an oversized profile gets a
// validation message rather than a truncated read.
const maxRequestBytes = 4 * MaxBytes

// Handler is the private n8n-facing surface, behind the same shared secret as
// the other /api/private endpoints.
type Handler struct {
	secret  string
	service *Service
}

func NewHandler(secret string, service *Service) *Handler {
	return &Handler{secret: secret, service: service}
}

func (h *Handler) authorized(w http.ResponseWriter, r *http.Request) bool {
	if h.secret == "" || r.Header.Get("X-Enrichment-Secret") != h.secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// Get returns the accepted profile as Markdown.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r) {
		return
	}
	text, err := h.service.Current(r.Context())
	if errors.Is(err, ErrNoProfile) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.PreferencesLoadFailed, Msg: "read preference profile failed", Err: err}, "component", "preferences")
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	io.WriteString(w, text)
}

// Put stores the request body, Markdown, as the accepted profile. The PWA's
// editor is the usual way in (ADR-0015); this stays for scripted imports.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r) {
		return
	}
	defer r.Body.Close()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		http.Error(w, "profile too large", http.StatusRequestEntityTooLarge)
		return
	}
	_, changed, err := h.service.Replace(r.Context(), string(body))
	var invalid *InvalidError
	if errors.As(err, &invalid) {
		http.Error(w, invalid.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.PreferencesSaveFailed, Msg: "store preference profile failed", Err: err}, "component", "preferences")
		http.Error(w, "store failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"changed": changed})
}

// Regenerate rewrites the accepted profile from Reader evidence and returns
// it with the profile it replaced, so n8n's nightly run can report a change.
func (h *Handler) Regenerate(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(w, r) {
		return
	}
	ctx := evidence.WithOp(r.Context(), evidence.PreferencesRegenerate)
	result, err := h.service.Regenerate(ctx)
	if errors.Is(err, ErrNoProfile) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		evidence.Error(ctx, evidence.Failure{Code: evidence.PreferencesRegenerateFailed, Msg: "preference regeneration failed", Err: err}, "component", "preferences")
		http.Error(w, "regeneration failed", http.StatusBadGateway)
		return
	}
	// Without new votes or Opens there was nothing to do, which counts.
	evidence.Heartbeat(ctx, evidence.PreferencesRegenerate, "preferences regenerated", "component", "preferences",
		"changed", result.Changed, "signals", result.Signals)
	writeJSON(w, result)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
