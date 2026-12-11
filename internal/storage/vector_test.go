package storage

import "testing"

func TestParseVectorReadsPgvectorsTextForm(t *testing.T) {
	got, err := parseVector("[0.5,-1,1e-07,3]")
	if err != nil || len(got) != 4 || got[0] != 0.5 || got[1] != -1 || got[2] != 1e-7 || got[3] != 3 {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := parseVector("[]"); err != nil || len(got) != 0 {
		t.Errorf("empty = %v, %v", got, err)
	}
	if _, err := parseVector("[1,x]"); err == nil {
		t.Error("a malformed vector was read")
	}
}

func TestVectorLiteralIsPgvectorsTextForm(t *testing.T) {
	if got := vectorLiteral([]float32{0.5, -1, 1e-7, 3}); got != "[0.5,-1,1e-07,3]" {
		t.Errorf("got %q", got)
	}
	if got := vectorLiteral(nil); got != "[]" {
		t.Errorf("empty = %q", got)
	}
}
