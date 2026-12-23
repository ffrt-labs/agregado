package stories

import "context"

// VerdictCache keeps a judge's answer per ordered pair of ids, so a pair is
// never judged twice: story_match's here, continuation's in internal/threads.
type VerdictCache interface {
	Verdict(ctx context.Context, a, b string) (yes, found bool, err error)
	SaveVerdict(ctx context.Context, a, b string, yes bool) error
}

// Judged answers for the pair (a, b) from cache, else asks judge and caches
// its answer. A failed judgement is not cached, so it is asked again.
func Judged(ctx context.Context, cache VerdictCache, a, b string, judge func(context.Context) (bool, error)) (bool, error) {
	if yes, found, err := cache.Verdict(ctx, a, b); err != nil || found {
		return yes, err
	}
	yes, err := judge(ctx)
	if err != nil {
		return false, err
	}
	return yes, cache.SaveVerdict(ctx, a, b, yes)
}
