package handlers

import (
	"hotel-management-backend/internal/database"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestOccupancyPercent(t *testing.T) {
	cases := []struct {
		name     string
		occupied int64
		total    int64
		expected float64
	}{
		{"no rooms", 0, 0, 0},
		{"half full", 5, 10, 50},
		{"one third", 1, 3, 33.3},
		{"rounded up", 2, 3, 66.7},
		{"full", 4, 4, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OccupancyPercent(tc.occupied, tc.total); got != tc.expected {
				t.Errorf("OccupancyPercent(%d, %d) = %v, want %v", tc.occupied, tc.total, got, tc.expected)
			}
		})
	}
}

func TestBuildNightAuditSummary(t *testing.T) {
	id := pgtype.UUID{Bytes: [16]byte{1, 2, 3}, Valid: true}
	counts := database.NightAuditCountsRow{
		ArrivalsScheduled:   4,
		ArrivalsActual:      3,
		DeparturesScheduled: 2,
		DeparturesActual:    1,
		NoShows:             1,
		TotalRooms:          10,
		OccupiedRooms:       5,
		Revenue:             12000,
		PendingPayments:     2,
		InhouseBalance:      3000,
	}
	noShows := []database.MarkNoShowsForDateRow{{
		ID:               id,
		BookingReference: "#ABC123",
		UserName:         "Test Guest",
		Phone:            "01234567890",
	}}

	got := BuildNightAuditSummary(counts, noShows)

	if got.ArrivalsScheduled != 4 || got.ArrivalsActual != 3 {
		t.Errorf("arrival counts = %d/%d, want 4/3", got.ArrivalsScheduled, got.ArrivalsActual)
	}
	if got.DeparturesScheduled != 2 || got.DeparturesActual != 1 {
		t.Errorf("departure counts = %d/%d, want 2/1", got.DeparturesScheduled, got.DeparturesActual)
	}
	if got.NoShows != 1 {
		t.Errorf("no shows = %d, want 1", got.NoShows)
	}
	if got.OccupancyPercent != 50 {
		t.Errorf("occupancy = %v, want 50", got.OccupancyPercent)
	}
	if got.Revenue != 12000 || got.PendingPayments != 2 || got.InhouseBalance != 3000 {
		t.Errorf("money fields = %d/%d/%d", got.Revenue, got.PendingPayments, got.InhouseBalance)
	}
	if len(got.NoShowBookings) != 1 {
		t.Fatalf("no show bookings len = %d, want 1", len(got.NoShowBookings))
	}
	if got.NoShowBookings[0].BookingReference != "#ABC123" || got.NoShowBookings[0].UserName != "Test Guest" {
		t.Errorf("no-show row = %+v", got.NoShowBookings[0])
	}
}

func TestNoShowTransitionRules(t *testing.T) {
	cases := []struct {
		name     string
		from     string
		to       string
		expected bool
	}{
		{"confirmed to no-show", BookingStatusConfirmed, BookingStatusNoShow, true},
		{"pending to no-show", BookingStatusPending, BookingStatusNoShow, false},
		{"checked-in to no-show", BookingStatusCheckedIn, BookingStatusNoShow, false},
		{"no-show is final", BookingStatusNoShow, BookingStatusCheckedIn, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := canTransitionBooking(tc.from, tc.to); got != tc.expected {
				t.Errorf("canTransitionBooking(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.expected)
			}
		})
	}
}
