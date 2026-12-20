package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type NightAuditHandler struct {
	DB   *database.Queries
	Pool *pgxpool.Pool
}

func NewNightAuditHandler(db *database.Queries, pool *pgxpool.Pool) *NightAuditHandler {
	return &NightAuditHandler{DB: db, Pool: pool}
}

// NightAuditNoShow is one booking marked as a no-show by the audit.
type NightAuditNoShow struct {
	ID               string `json:"id"`
	BookingReference string `json:"booking_reference"`
	UserName         string `json:"user_name"`
	Phone            string `json:"phone"`
}

// NightAuditSummary is the stored snapshot for one business date.
type NightAuditSummary struct {
	ArrivalsScheduled   int64              `json:"arrivals_scheduled"`
	ArrivalsActual      int64              `json:"arrivals_actual"`
	DeparturesScheduled int64              `json:"departures_scheduled"`
	DeparturesActual    int64              `json:"departures_actual"`
	NoShows             int64              `json:"no_shows"`
	TotalRooms          int64              `json:"total_rooms"`
	OccupiedRooms       int64              `json:"occupied_rooms"`
	OccupancyPercent    float64            `json:"occupancy_percent"`
	Revenue             int64              `json:"revenue"`
	PendingPayments     int64              `json:"pending_payments"`
	InhouseBalance      int64              `json:"inhouse_balance"`
	NoShowBookings      []NightAuditNoShow `json:"no_show_bookings"`
}

// NightAuditResponse is one audit row ready for the client.
type NightAuditResponse struct {
	ID           int64           `json:"id"`
	BusinessDate string          `json:"business_date"`
	RunBy        string          `json:"run_by,omitempty"`
	RunByName    string          `json:"run_by_name,omitempty"`
	RunAt        string          `json:"run_at"`
	NoShowCount  int32           `json:"no_show_count"`
	Summary      json.RawMessage `json:"summary"`
}

// OccupancyPercent returns occupied / total * 100, rounded to one decimal.
func OccupancyPercent(occupied, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(occupied)/float64(total)*1000) / 10
}

// BuildNightAuditSummary combines the database counts and no-show list into
// the snapshot that is stored with the audit.
func BuildNightAuditSummary(counts database.NightAuditCountsRow, noShows []database.MarkNoShowsForDateRow) NightAuditSummary {
	list := make([]NightAuditNoShow, 0, len(noShows))
	for _, n := range noShows {
		list = append(list, NightAuditNoShow{
			ID:               uuidString(n.ID),
			BookingReference: n.BookingReference,
			UserName:         n.UserName,
			Phone:            n.Phone,
		})
	}
	return NightAuditSummary{
		ArrivalsScheduled:   counts.ArrivalsScheduled,
		ArrivalsActual:      counts.ArrivalsActual,
		DeparturesScheduled: counts.DeparturesScheduled,
		DeparturesActual:    counts.DeparturesActual,
		NoShows:             counts.NoShows,
		TotalRooms:          counts.TotalRooms,
		OccupiedRooms:       counts.OccupiedRooms,
		OccupancyPercent:    OccupancyPercent(counts.OccupiedRooms, counts.TotalRooms),
		Revenue:             counts.Revenue,
		PendingPayments:     counts.PendingPayments,
		InhouseBalance:      counts.InhouseBalance,
		NoShowBookings:      list,
	}
}

func hotelTodayString() string {
	return time.Now().In(hotelLocation()).Format("2006-01-02")
}

// parseNightAuditDate validates the requested business date. An empty value
// means today in the hotel timezone. Future dates are not allowed.
func parseNightAuditDate(s string) (pgtype.Date, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		s = hotelTodayString()
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return pgtype.Date{}, "Invalid date, use YYYY-MM-DD"
	}
	if s > hotelTodayString() {
		return pgtype.Date{}, "Cannot run night audit for a future date"
	}
	return pgtype.Date{Time: t, Valid: true}, ""
}

func (h *NightAuditHandler) nightAuditResponse(ctx context.Context, a database.NightAudit) NightAuditResponse {
	r := NightAuditResponse{
		ID:           a.ID,
		BusinessDate: a.BusinessDate.Time.Format("2006-01-02"),
		RunBy:        uuidString(a.RunBy),
		RunAt:        optionalTime(a.RunAt),
		NoShowCount:  a.NoShowCount,
		Summary:      json.RawMessage(a.Summary),
	}
	if a.RunBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, a.RunBy); err == nil {
			r.RunByName = u.UserName
		}
	}
	return r
}

// POST /admin/night-audit (admin only)
func (h *NightAuditHandler) RunNightAudit(c *gin.Context) {
	var req struct {
		Date string `json:"date"`
	}
	_ = c.ShouldBindJSON(&req)

	date, msg := parseNightAuditDate(req.Date)
	if msg != "" {
		badRequest(c, msg)
		return
	}

	ctx := c.Request.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start night audit"})
		return
	}
	defer tx.Rollback(ctx)
	q := h.DB.WithTx(tx)

	if _, err := q.GetNightAuditByDate(ctx, date); err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Night audit already run for this date"})
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check night audit"})
		return
	}

	noShows, err := q.MarkNoShowsForDate(ctx, date)
	if err != nil {
		log.Printf("[NightAudit] mark no-shows: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to mark no-shows"})
		return
	}

	counts, err := q.NightAuditCounts(ctx, date)
	if err != nil {
		log.Printf("[NightAudit] counts: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to calculate night audit"})
		return
	}

	summary := BuildNightAuditSummary(counts, noShows)
	encoded, err := json.Marshal(summary)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to build night audit summary"})
		return
	}

	audit, err := q.InsertNightAudit(ctx, database.InsertNightAuditParams{
		BusinessDate: date,
		RunBy:        staffActorID(c),
		NoShowCount:  int32(len(noShows)),
		Summary:      encoded,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Night audit already run for this date"})
			return
		}
		log.Printf("[NightAudit] insert: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save night audit"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save night audit"})
		return
	}

	dateStr := date.Time.Format("2006-01-02")
	logAudit(c, h.DB, "night_audit.run", "night_audit", fmt.Sprint(audit.ID),
		fmt.Sprintf("Ran night audit for %s (%d no-shows, revenue ৳%d)", dateStr, len(noShows), summary.Revenue),
		map[string]any{"business_date": dateStr, "no_show_count": len(noShows), "revenue": summary.Revenue})
	_ = h.DB.LogActivity(ctx, fmt.Sprintf("Ran night audit for %s (%d no-shows)", dateStr, len(noShows)))

	c.JSON(http.StatusCreated, h.nightAuditResponse(ctx, audit))
}

// GET /admin/night-audit?date=YYYY-MM-DD (admin only)
func (h *NightAuditHandler) GetNightAudit(c *gin.Context) {
	date, msg := parseNightAuditDate(c.Query("date"))
	if msg != "" {
		badRequest(c, msg)
		return
	}
	ctx := c.Request.Context()
	audit, err := h.DB.GetNightAuditByDate(ctx, date)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Night audit not found for this date"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load night audit"})
		return
	}
	c.JSON(http.StatusOK, h.nightAuditResponse(ctx, audit))
}

// GET /admin/night-audit/history (admin only)
func (h *NightAuditHandler) ListNightAudits(c *gin.Context) {
	page, size, offset := pageParams(c)
	ctx := c.Request.Context()
	rows, err := h.DB.ListNightAudits(ctx, database.ListNightAuditsParams{
		PageLimit:  int32(size),
		PageOffset: int32(offset),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load night audit history"})
		return
	}
	total, err := h.DB.CountNightAudits(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to count night audits"})
		return
	}
	out := make([]NightAuditResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, h.nightAuditResponse(ctx, r))
	}
	c.JSON(http.StatusOK, gin.H{
		"audits":    out,
		"total":     total,
		"page":      page,
		"page_size": size,
	})
}
