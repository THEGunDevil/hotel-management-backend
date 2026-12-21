package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type ControlHandler struct {
	DB *database.Queries
}

func NewControlHandler(db *database.Queries) *ControlHandler {
	return &ControlHandler{DB: db}
}

// GET /admin/dashboard (staff and admin): real numbers only.
func (h *ControlHandler) GetDashboard(c *gin.Context) {
	ctx := c.Request.Context()
	stats, err := h.DB.DashboardStats(ctx)
	if err != nil {
		log.Printf("[Dashboard] stats: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load dashboard"})
		return
	}
	days, err := h.DB.RevenueByDay(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load revenue chart"})
		return
	}
	occupancy := 0.0
	if stats.TotalRooms > 0 {
		occupancy = float64(stats.OccupiedRooms) / float64(stats.TotalRooms) * 100
	}
	chart := make([]gin.H, 0, len(days))
	for _, d := range days {
		chart = append(chart, gin.H{"day": d.Day, "amount": d.Amount})
	}
	c.JSON(http.StatusOK, gin.H{
		"arrivals_today":    stats.ArrivalsToday,
		"departures_today":  stats.DeparturesToday,
		"pending_requests":  stats.PendingRequests,
		"pending_payments":  stats.PendingPayments,
		"total_rooms":       stats.TotalRooms,
		"occupied_rooms":    stats.OccupiedRooms,
		"occupancy_percent": occupancy,
		"revenue_today":     stats.RevenueToday,
		"revenue_week":      stats.RevenueWeek,
		"revenue_month":     stats.RevenueMonth,
		"revenue_chart":     chart,
	})
}

// GET /admin/calendar?from=YYYY-MM-DD&to=YYYY-MM-DD (staff and admin)
func (h *ControlHandler) GetCalendar(c *gin.Context) {
	from, err1 := time.Parse("2006-01-02", c.DefaultQuery("from", ""))
	to, err2 := time.Parse("2006-01-02", c.Query("to"))
	if err1 != nil || err2 != nil {
		badRequest(c, "from and to dates are required (YYYY-MM-DD).")
		return
	}
	if !to.After(from) || to.Sub(from) > 62*24*time.Hour {
		badRequest(c, "Date range must be 1 to 62 days.")
		return
	}
	ctx := c.Request.Context()
	rooms, err := h.DB.ListRooms(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch rooms"})
		return
	}
	bookings, err := h.DB.ListCalendarBookings(ctx, database.ListCalendarBookingsParams{
		RangeStart: pgtype.Date{Time: from, Valid: true},
		RangeEnd:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch calendar bookings"})
		return
	}
	if bookings == nil {
		bookings = []database.ListCalendarBookingsRow{}
	}
	if rooms == nil {
		rooms = []database.Room{}
	}
	c.JSON(http.StatusOK, gin.H{
		"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"),
		"rooms": rooms, "bookings": bookings,
	})
}

// GET /admin/audit-logs (admin only)
func (h *ControlHandler) ListAuditLogs(c *gin.Context) {
	page, size, offset := pageParams(c)
	ctx := c.Request.Context()
	arg := database.ListAuditLogsParams{
		EntityType: strings.TrimSpace(c.Query("entity_type")),
		Actor:      strings.TrimSpace(c.Query("actor")),
		Search:     strings.TrimSpace(c.Query("search")),
		DateFrom:   parseOptionalDate(c.Query("date_from")),
		DateTo:     parseOptionalDate(c.Query("date_to")),
		PageLimit:  int32(size),
		PageOffset: int32(offset),
	}
	rows, err := h.DB.ListAuditLogs(ctx, arg)
	if err != nil {
		log.Printf("[Audit] list: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load audit log"})
		return
	}
	total, err := h.DB.CountAuditLogs(ctx, database.CountAuditLogsParams{
		EntityType: arg.EntityType, Actor: arg.Actor, Search: arg.Search,
		DateFrom: arg.DateFrom, DateTo: arg.DateTo,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to count audit log"})
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"id": r.ID, "actor_id": uuidString(r.ActorID), "actor_name": r.ActorName,
			"actor_role": r.ActorRole, "action": r.Action, "entity_type": r.EntityType,
			"entity_id": r.EntityID, "summary": r.Summary,
			"details": json.RawMessage(r.Details), "created_at": r.CreatedAt.Time.Format(dateTimeFormat),
		})
	}
	c.JSON(http.StatusOK, gin.H{"logs": out, "total": total, "page": page, "page_size": size})
}

// GET /crm/guests (staff and admin)
func (h *ControlHandler) ListGuestCRM(c *gin.Context) {
	page, size, offset := pageParams(c)
	arg := database.ListGuestCRMParams{
		Search:     strings.TrimSpace(c.Query("search")),
		Filter:     strings.TrimSpace(c.Query("filter")),
		PageOffset: int32(offset), PageLimit: int32(size),
	}
	ctx := c.Request.Context()
	rows, err := h.DB.ListGuestCRM(ctx, arg)
	if err != nil {
		log.Printf("[CRM] list: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load guests"})
		return
	}
	total, err := h.DB.CountGuestCRM(ctx, database.CountGuestCRMParams{
		Search: arg.Search, Filter: arg.Filter,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to count guests"})
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"phone": r.Phone, "name": nullableAny(r.Name), "email": r.Email,
			"booking_count": r.BookingCount, "completed_stays": r.CompletedStays,
			"last_booking_at": nullableAny(r.LastBookingAt), "has_account": r.HasAccount,
			"user_id": nullableAny(r.UserID), "total_booked": r.TotalBooked,
			"total_spent": r.TotalSpent, "notes": r.Notes, "is_blacklisted": r.IsBlacklisted,
		})
	}
	c.JSON(http.StatusOK, gin.H{"guests": out, "total": total, "page": page, "page_size": size})
}

// GET /crm/guests/:phone (staff and admin)
func (h *ControlHandler) GetGuestCRM(c *gin.Context) {
	phone := normalizePhone(c.Param("phone"))
	if !validPhone(phone) {
		badRequest(c, "Invalid phone number.")
		return
	}
	ctx := c.Request.Context()
	notes, blacklisted := "", false
	if gp, err := h.DB.GetGuestProfileByPhone(ctx, phone); err == nil {
		notes, blacklisted = gp.Notes, gp.IsBlacklisted
	}
	bookings, err := h.DB.ListBookingsByPhoneForCRM(ctx, phone)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load guest bookings"})
		return
	}
	rows := make([]gin.H, 0, len(bookings))
	for _, b := range bookings {
		rows = append(rows, gin.H{
			"id": uuidString(b.ID), "booking_reference": b.BookingReference,
			"user_name": b.UserName, "phone": b.Phone, "room_id": uuidString(b.RoomID),
			"room_number": b.RoomNumber, "check_in": b.CheckIn.Time.Format("2006-01-02"),
			"check_out": b.CheckOut.Time.Format("2006-01-02"), "total": b.Total, "extra": b.Extra,
			"status": b.Status, "source": b.Source, "notes": b.Notes,
			"created_at": b.CreatedAt.Time.Format(dateTimeFormat),
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"phone": phone, "notes": notes, "is_blacklisted": blacklisted, "bookings": rows,
	})
}

// PUT /crm/guests/:phone (admin only)
func (h *ControlHandler) UpdateGuestCRM(c *gin.Context) {
	phone := normalizePhone(c.Param("phone"))
	if !validPhone(phone) {
		badRequest(c, "Invalid phone number.")
		return
	}
	var req struct {
		Notes         string `json:"notes"`
		IsBlacklisted bool   `json:"is_blacklisted"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "Invalid request body.")
		return
	}
	notes := strings.TrimSpace(req.Notes)
	if len(notes) > 1000 {
		badRequest(c, "Notes must be under 1000 characters.")
		return
	}
	profile, err := h.DB.UpsertGuestProfile(c.Request.Context(), database.UpsertGuestProfileParams{
		Phone: phone, Notes: notes, IsBlacklisted: req.IsBlacklisted,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save guest notes"})
		return
	}
	logAudit(c, h.DB, "guest.update", "guest", phone,
		fmt.Sprintf("Updated guest %s (blacklist: %v)", phone, profile.IsBlacklisted),
		map[string]any{"is_blacklisted": profile.IsBlacklisted})
	c.JSON(http.StatusOK, gin.H{
		"phone": profile.Phone, "notes": profile.Notes,
		"is_blacklisted": profile.IsBlacklisted,
	})
}

// GET /admin/search?q= (staff and admin)
func (h *ControlHandler) GlobalSearch(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if len(q) < 2 {
		c.JSON(http.StatusOK, gin.H{"bookings": []any{}, "users": []any{}, "rooms": []any{}})
		return
	}
	if len(q) > 60 {
		q = q[:60]
	}
	ctx := c.Request.Context()
	bookings, err := h.DB.GlobalSearchBookings(ctx, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Search failed"})
		return
	}
	if bookings == nil {
		bookings = []database.GlobalSearchBookingsRow{}
	}
	users, err := h.DB.GlobalSearchUsers(ctx, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Search failed"})
		return
	}
	if users == nil {
		users = []database.GlobalSearchUsersRow{}
	}
	lower := strings.ToLower(q)
	rooms := make([]gin.H, 0)
	if allRooms, err := h.DB.ListRooms(ctx); err == nil {
		for _, r := range allRooms {
			if strings.Contains(strings.ToLower(r.Number), lower) || strings.Contains(strings.ToLower(r.Type), lower) {
				rooms = append(rooms, gin.H{"id": uuidString(r.ID), "number": r.Number, "type": r.Type, "status": r.Status})
				if len(rooms) >= 5 {
					break
				}
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"bookings": bookings, "users": users, "rooms": rooms})
}

// GET /admin/payments/:id? not needed; POST verify/reject below.

func parsePaymentID(c *gin.Context) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(c.Param("id"))
	if err != nil {
		badRequest(c, "Invalid payment id.")
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

// POST /payments/:id/verify (admin only)
func (h *PaymentHandler) VerifyPayment(c *gin.Context) {
	h.setPaymentStatus(c, "Verified", "payment.verify")
}

// POST /payments/:id/reject (admin only)
func (h *PaymentHandler) RejectPayment(c *gin.Context) {
	h.setPaymentStatus(c, "Rejected", "payment.reject")
}

func (h *PaymentHandler) setPaymentStatus(c *gin.Context, status, action string) {
	id, ok := parsePaymentID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	payment, err := h.DB.GetPaymentByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Payment not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load payment"})
		return
	}
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start payment update"})
		return
	}
	defer tx.Rollback(ctx)
	q := h.DB.WithTx(tx)
	booking, err := q.LockBookingForUpdate(ctx, payment.BookingID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to lock booking"})
		return
	}
	// Reload after acquiring the same lock used by payment creation.
	payment, err = q.GetPaymentByID(ctx, id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reload payment"})
		return
	}
	if payment.Status == status {
		if err := tx.Commit(ctx); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to finish payment update"})
			return
		}
		c.JSON(http.StatusOK, h.paymentResponse(c.Request.Context(), payment))
		return
	}
	if status == "Verified" {
		if booking.Status == BookingStatusCancelled {
			c.JSON(http.StatusConflict, gin.H{"error": "Cannot verify a payment for a cancelled booking."})
			return
		}
		committed, err := q.SumCommittedPayments(ctx, database.SumCommittedPaymentsParams{
			BookingID: payment.BookingID, ExcludeID: id,
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to calculate payment balance"})
			return
		}
		if !paymentFits(booking.Total, booking.Extra, committed, payment.Amount) {
			c.JSON(http.StatusConflict, gin.H{"error": "Payment exceeds the remaining balance."})
			return
		}
	}
	updated, err := q.UpdatePaymentStatus(ctx, database.UpdatePaymentStatusParams{
		ID: id, Status: status,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update payment"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit payment update"})
		return
	}
	logAudit(c, h.DB, action, "payment", uuidString(id),
		fmt.Sprintf("Payment ৳%d (%s) set to %s", payment.Amount, payment.Method, status), nil)
	c.JSON(http.StatusOK, h.paymentResponse(c.Request.Context(), updated))
}
