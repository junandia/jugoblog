package models

import (
	"fmt"
	"testing"
)

func TestABVariantFairDeterministic(t *testing.T) {
	a, b := 0, 0
	for i := 0; i < 1000; i++ {
		h := VisitorHash(fmt.Sprintf("10.0.0.%d", i%250), fmt.Sprintf("ua-%d", i), "2026-12-19")
		v := ABVariant(7, h)
		if v != ABVariant(7, h) {
			t.Fatal("varian tidak deterministik")
		}
		if v == "a" {
			a++
		} else {
			b++
		}
	}
	if a < 400 || b < 400 {
		t.Fatalf("pembagian tidak adil: a=%d b=%d", a, b)
	}
}
