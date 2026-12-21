package handlers

import (
	"math"
	"testing"
)

func TestPaymentFits(t *testing.T) {
	for _, tc := range []struct {
		name         string
		total, extra int32
		committed    int64
		amount       int32
		want         bool
	}{
		{"first deposit", 1000, 0, 0, 300, true},
		{"remaining balance", 1000, 200, 900, 300, true},
		{"over balance", 1000, 200, 900, 301, false},
		{"pending reserves balance", 1000, 0, 800, 300, false},
		{"zero amount", 1000, 0, 0, 0, false},
		{"negative amount", 1000, 0, 0, -1, false},
		{"existing overpayment", 1000, 0, 1200, 1, false},
		{"large totals", math.MaxInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := paymentFits(tc.total, tc.extra, tc.committed, tc.amount); got != tc.want {
				t.Fatalf("paymentFits = %v, want %v", got, tc.want)
			}
		})
	}
}
