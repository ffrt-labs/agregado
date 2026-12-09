package main

import (
	"math"
	"testing"
)

func TestCosineDistance(t *testing.T) {
	tests := []struct {
		a, b []float32
		want float64
	}{
		{[]float32{1, 0}, []float32{1, 0}, 0},
		{[]float32{1, 0}, []float32{0, 1}, 1},
		{[]float32{1, 0}, []float32{-1, 0}, 2},
		{[]float32{3, 4}, []float32{6, 8}, 0},
	}
	for _, tt := range tests {
		got, err := cosineDistance(tt.a, tt.b)
		if err != nil || math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("cosineDistance(%v, %v) = %v, %v; want %v", tt.a, tt.b, got, err, tt.want)
		}
	}
	if _, err := cosineDistance([]float32{1}, []float32{1, 2}); err == nil {
		t.Error("vectors of different dimensions were compared")
	}
}

func TestEveryCaseSaysWhatItExpects(t *testing.T) {
	same, different := 0, 0
	for _, c := range cases {
		if c.Name == "" || c.A.Title == "" || c.B.Title == "" {
			t.Errorf("incomplete case %+v", c)
		}
		if c.SameEvent {
			same++
		} else {
			different++
		}
	}
	// The ticket's two acceptance pairs: one event across languages, and one
	// company's two announcements.
	if same == 0 || different == 0 {
		t.Errorf("cases cover same=%d different=%d; want both", same, different)
	}
}

func TestAVerdictPassesOnlyWhenItMatchesAndTheDistanceAllowsIt(t *testing.T) {
	sameCase := pairCase{SameEvent: true}
	if !passes(sameCase, 0.2, true, 0.45) {
		t.Error("a near, confirmed same-event pair failed")
	}
	if passes(sameCase, 0.6, true, 0.45) {
		t.Error("a same-event pair beyond the distance threshold passed: it would never reach the judge")
	}
	if passes(sameCase, 0.2, false, 0.45) {
		t.Error("a rejected same-event pair passed")
	}
	differentCase := pairCase{SameEvent: false}
	if !passes(differentCase, 0.2, false, 0.45) || !passes(differentCase, 0.9, true, 0.45) {
		t.Error("a different-event pair kept apart failed")
	}
	if passes(differentCase, 0.2, true, 0.45) {
		t.Error("a different-event pair that would be merged passed")
	}
}
