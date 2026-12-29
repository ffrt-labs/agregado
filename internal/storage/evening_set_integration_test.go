//go:build integration

package storage

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/eveningset/eveningsettest"
)

func TestEveningSetRepoKeepsTheContract(t *testing.T) {
	eveningsettest.StoreContract(t, func(t *testing.T) eveningsettest.Store { return NewEveningSetRepo(migratedDB(t)) })
}

// The page and the notification check can build at the same moment.
func TestTwoSetsSavedAtOnceLeaveOneWhole(t *testing.T) {
	ctx := context.Background()
	repo := NewEveningSetRepo(migratedDB(t))
	for d := 1; d <= 10; d++ {
		evening := time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC)
		var wg sync.WaitGroup
		for _, ref := range []string{"a", "b", "c", "d"} {
			wg.Go(func() {
				set := eveningset.Set{Evening: evening, BuiltAt: evening}
				for i := range eveningset.MaxItems {
					set.Items = append(set.Items, eveningset.Item{Position: i + 1, Kind: eveningset.Bookmark, Ref: ref + string(rune('0'+i)), Title: ref})
				}
				if err := repo.Save(ctx, set); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		set, found, err := repo.Set(ctx, evening)
		if err != nil || !found || len(set.Items) != eveningset.MaxItems {
			t.Fatalf("set = %+v, %v, %v", set, found, err)
		}
		for _, item := range set.Items {
			if item.Title != set.Items[0].Title {
				t.Fatalf("a set of two builds: %+v", set.Items)
			}
		}
	}
}
