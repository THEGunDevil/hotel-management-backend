package handlers

import (
	"testing"
	"time"
)

func TestHotelCalendarDate(t *testing.T) {
	location := time.FixedZone("Dhaka", 6*60*60)
	now := time.Date(2026, 12, 20, 19, 30, 0, 0, time.UTC)
	want := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if got := hotelCalendarDate(now, location); !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("hotelCalendarDate() = %v, want %v", got, want)
	}
}

func TestIsPastDate(t *testing.T) {
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		checkIn  time.Time
		expected bool
	}{
		{"past date", time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), true},
		{"today", today, false},
		{"future date", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPastDate(tc.checkIn, today); got != tc.expected {
				t.Errorf("IsPastDate(%v, %v) = %v, want %v", tc.checkIn, today, got, tc.expected)
			}
		})
	}
}

func TestNightsBetween(t *testing.T) {
	cases := []struct {
		name     string
		checkIn  time.Time
		checkOut time.Time
		expected int
	}{
		{"one night", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), 1},
		{"three nights", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), 3},
		{"zero nights", time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NightsBetween(tc.checkIn, tc.checkOut); got != tc.expected {
				t.Errorf("NightsBetween = %d, want %d", got, tc.expected)
			}
		})
	}
}

func TestStayTooLong(t *testing.T) {
	cases := []struct {
		name      string
		nights    int
		maxNights int
		expected  bool
	}{
		{"within limit", 5, 30, false},
		{"at limit", 30, 30, false},
		{"over limit", 31, 30, true},
		{"one night", 1, 30, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StayTooLong(tc.nights, tc.maxNights); got != tc.expected {
				t.Errorf("StayTooLong(%d, %d) = %v, want %v", tc.nights, tc.maxNights, got, tc.expected)
			}
		})
	}
}

func TestGuestsOverCapacity(t *testing.T) {
	cases := []struct {
		name     string
		guests   int
		capacity int
		expected bool
	}{
		{"under capacity", 1, 2, false},
		{"at capacity", 2, 2, false},
		{"over capacity", 3, 2, true},
		{"zero guests", 0, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GuestsOverCapacity(tc.guests, tc.capacity); got != tc.expected {
				t.Errorf("GuestsOverCapacity(%d, %d) = %v, want %v", tc.guests, tc.capacity, got, tc.expected)
			}
		})
	}
}

func TestValidateDepositMethod(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	cases := []struct {
		name          string
		paymentPlan   string
		depositMethod *string
		expectErr     bool
	}{
		{"pay at hotel no method", "Pay at hotel", nil, false},
		{"advance requires method", "Advance deposit", nil, true},
		{"advance empty method", "Advance deposit", strPtr(""), true},
		{"advance valid cash", "Advance deposit", strPtr("Cash"), false},
		{"advance valid bkash", "Advance deposit", strPtr("bKash"), false},
		{"advance invalid method", "Advance deposit", strPtr("Bitcoin"), true},
		{"pay at hotel invalid method ignored? ", "Pay at hotel", strPtr("Bitcoin"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateDepositMethod(tc.paymentPlan, tc.depositMethod)
			if tc.expectErr && err == nil {
				t.Errorf("expected error, got nil")
			}
			if !tc.expectErr && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}
