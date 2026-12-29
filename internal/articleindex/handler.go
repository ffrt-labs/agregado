package articleindex

import (
	"encoding/json"
	"net/http"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

type Handler struct {
	secret  string
	service *Service
}

func NewHandler(secret string, service *Service) *Handler {
	return &Handler{secret: secret, service: service}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" || r.Header.Get("X-Enrichment-Secret") != h.secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	defer r.Body.Close()
	var request Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if err := request.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx := evidence.WithOp(r.Context(), evidence.ArticleEnrich)
	record, created, err := h.service.Process(ctx, request)
	if err != nil {
		evidence.Error(ctx, evidence.Failure{Code: evidence.ArticleEnrichFailed, Msg: "enrichment failed", Err: err},
			"component", "articleindex", "article_id", record.ID, "entry_id", request.MinifluxEntryID)
		http.Error(w, "enrichment failed", http.StatusInternalServerError)
		return
	}
	// A repeated request finds the Article already claimed and does nothing.
	if created {
		evidence.Heartbeat(ctx, evidence.ArticleEnrich, "article enriched", "component", "articleindex", "article_id", record.ID, "kind", string(record.Kind))
	}
	w.Header().Set("Content-Type", "application/json")
	if created {
		w.WriteHeader(http.StatusCreated)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	json.NewEncoder(w).Encode(map[string]any{"id": record.ID, "status": record.Status, "created": created})
}
