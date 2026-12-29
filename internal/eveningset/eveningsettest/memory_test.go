package eveningsettest

import (
	"testing"
)

func TestMemoryKeepsTheContract(t *testing.T) {
	StoreContract(t, func(*testing.T) Store { return &Memory{} })
}
