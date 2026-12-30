package digestartifact

import (
	"context"
	"slices"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
)

// Exclusions says which of the given Articles a Digest must not show on their
// own, by ID. A Story keeps its Articles whatever the answer.
type Exclusions interface {
	LeftOut(ctx context.Context, articles []Article) (ids []string, err error)
}

// WithExclusions leaves Articles out before anything is ranked or limited, so
// the next best take their places. Without it every Article is a candidate.
func WithExclusions(e Exclusions) Option {
	return func(s *Service) { s.exclusions = e }
}

// exclusionsTimeout is as long as a Digest waits for the answer.
const exclusionsTimeout = 10 * time.Second

// leaveOut is the Articles without the excluded ones, or all of them when that
// cannot be worked out: the Digest never depends on the answer.
func (s *Service) leaveOut(ctx context.Context, day time.Time, articles []Article) []Article {
	if s.exclusions == nil || len(articles) == 0 {
		return articles
	}
	asking, cancel := context.WithTimeout(ctx, exclusionsTimeout)
	defer cancel()
	ids, err := s.exclusions.LeftOut(asking, articles)
	if err != nil {
		evidence.Error(ctx, evidence.Failure{Code: evidence.DigestExclusionsFailed, Msg: "digest: built without leaving any Article out", Err: err},
			"component", "digestartifact", "date", day.Format(time.DateOnly))
		return articles
	}
	return slices.DeleteFunc(slices.Clone(articles), func(a Article) bool { return slices.Contains(ids, a.ID) })
}
