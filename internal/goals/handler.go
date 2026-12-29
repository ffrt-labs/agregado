package goals

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// Reader reads every Goal.
type Reader interface {
	Goals(ctx context.Context) (List, error)
}

// Handler serves the Goals on the private API, behind the same shared secret
// as the other /api/private endpoints. They are changed only in Settings.
type Handler struct {
	secret string
	goals  Reader
}

func NewHandler(secret string, goals Reader) *Handler {
	return &Handler{secret: secret, goals: goals}
}

// Get answers with every Goal, active and Parked, and the active ones' version.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" || r.Header.Get("X-Enrichment-Secret") != h.secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	list, err := h.goals.Goals(r.Context())
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.GoalsLoadFailed, Msg: "read Goals failed", Err: err}, "component", "goals")
		http.Error(w, "read failed", http.StatusInternalServerError)
		return
	}
	if list == nil {
		list = List{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Version string `json:"version"`
		Goals   List   `json:"goals"`
	}{list.Version(), list})
}
