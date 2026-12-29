package eveningsettest

import (
	"testing"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	StoreContract(t, func(*testing.T) eveningset.Store { return &Memory{} })
}
