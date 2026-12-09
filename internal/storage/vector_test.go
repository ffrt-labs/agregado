package storage

import "testing"

func TestVectorLiteralIsPgvectorsTextForm(t *testing.T) {
	if got := vectorLiteral([]float32{0.5, -1, 1e-7, 3}); got != "[0.5,-1,1e-07,3]" {
		t.Errorf("got %q", got)
	}
	if got := vectorLiteral(nil); got != "[]" {
		t.Errorf("empty = %q", got)
	}
}
