// Package preferenceexport exposes the bounded Reader evidence n8n needs to
// regenerate PREFERENCES.md. It exports no Bookmark or Karakeep data.
package preferenceexport

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// Signal is one Article's or one Story's complete usable Reader evidence. It
// has at most one Open (its first) and one current explicit vote. A Story
// (Kind KindStory) is one piece of evidence: its Vote is never one per
// member Article (CONTEXT.md: Vote).
type Signal struct {
	// Kind is KindStory for a Story; "" for an Article.
	Kind string `json:"kind,omitempty"`
	// StoryID is set for a Story; ArticleID for an Article.
	StoryID string `json:"story_id,omitempty"`
	// Sources, Coverage and Section describe a Story: its Sources' titles,
	// how many reported it, and the Digest section it was in.
	Sources      []string   `json:"sources,omitempty"`
	Coverage     int        `json:"coverage,omitempty"`
	Section      string     `json:"section,omitempty"`
	ArticleID    string     `json:"article_id,omitempty"`
	CanonicalURL string     `json:"canonical_url"`
	Title        string     `json:"title"`
	Author       string     `json:"author,omitempty"`
	SourceID     string     `json:"source_id,omitempty"`
	Summary      string     `json:"summary,omitempty"`
	Tags         []string   `json:"tags"`
	OpenedAt     *time.Time `json:"opened_at,omitempty"`
	Vote         string     `json:"vote,omitempty"`
}

// KindStory marks a Story's Signal.
const KindStory = "story"

type Store interface {
	Signals(context.Context) ([]Signal, error)
}

// Merge reads every store's Signals, in order: Articles' and Stories'.
func Merge(stores ...Store) Store { return merged(stores) }

type merged []Store

func (m merged) Signals(ctx context.Context) ([]Signal, error) {
	var out []Signal
	for _, s := range m {
		signals, err := s.Signals(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, signals...)
	}
	return out, nil
}

type Handler struct {
	secret string
	store  Store
}

func NewHandler(secret string, store Store) *Handler {
	return &Handler{secret: secret, store: store}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" || r.Header.Get("X-Enrichment-Secret") != h.secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	signals, err := h.store.Signals(r.Context())
	if err != nil {
		evidence.Error(r.Context(), evidence.Failure{Code: evidence.FeedbackExportFailed, Msg: "preference signal export failed", Err: err}, "component", "preferenceexport")
		http.Error(w, "preference signal export failed", http.StatusInternalServerError)
		return
	}
	if signals == nil {
		signals = []Signal{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Signals []Signal `json:"signals"`
	}{Signals: signals})
}
