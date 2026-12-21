package handlers

import (
	"context"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PaymentHandler struct {
	DB   *database.Queries
	Pool *pgxpool.Pool
}

func NewPaymentHandler(db *database.Queries, pool *pgxpool.Pool) *PaymentHandler {
	return &PaymentHandler{DB: db, Pool: pool}
}

// PaymentResponse wraps a stored payment with the recorder's display name.
type PaymentResponse struct {
	database.Payment
	RecordedByName string `json:"recorded_by_name,omitempty"`
}

// PaymentDetailResponse wraps a payment-with-details row with the recorder's name.
type PaymentDetailResponse struct {
	database.ListPaymentsWithDetailsRow
	RecordedByName string `json:"recorded_by_name,omitempty"`
}

func (h *PaymentHandler) paymentDetailResponse(ctx context.Context, row database.ListPaymentsWithDetailsRow) PaymentDetailResponse {
	r := PaymentDetailResponse{ListPaymentsWithDetailsRow: row}
	if row.RecordedBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, row.RecordedBy); err == nil {
			r.RecordedByName = u.UserName
		}
	}
	return r
}

func (h *PaymentHandler) paymentDetailResponses(ctx context.Context, rows []database.ListPaymentsWithDetailsRow) []PaymentDetailResponse {
	out := make([]PaymentDetailResponse, len(rows))
	for i, r := range rows {
		out[i] = h.paymentDetailResponse(ctx, r)
	}
	return out
}

func (h *PaymentHandler) paymentResponse(ctx context.Context, p database.Payment) PaymentResponse {
	r := PaymentResponse{Payment: p}
	if p.RecordedBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, p.RecordedBy); err == nil {
			r.RecordedByName = u.UserName
		}
	}
	return r
}

type AddPaymentRequest struct {
	Amount int32   `json:"amount" binding:"required,gt=0"`
	Method string  `json:"method" binding:"required"`
	Kind   *string `json:"kind"`
	TrxID  string  `json:"trx_id"`
	Status string  `json:"status"`
}

// Pending payments reserve balance until rejected, so simultaneous recordings
// and later approvals cannot collectively exceed the booking total.
func paymentFits(total, extra int32, committed int64, amount int32) bool {
	return amount > 0 && committed >= 0 && committed <= int64(total)+int64(extra) &&
		int64(amount) <= int64(total)+int64(extra)-committed
}

// GET /api/payments (staff and admin)
func (h *PaymentHandler) GetPayments(c *gin.Context) {
	payments, err := h.DB.ListPaymentsWithDetails(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch payments"})
		return
	}
	if payments == nil {
		payments = []database.ListPaymentsWithDetailsRow{}
	}
	c.JSON(http.StatusOK, h.paymentDetailResponses(c.Request.Context(), payments))
}

// POST /api/bookings/:id/payments (staff and admin)
func (h *PaymentHandler) AddPayment(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req AddPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "Enter an amount and payment method.")
		return
	}
	if !allowedPaymentMethods[req.Method] {
		badRequest(c, "Method must be Cash, Card, bKash, Nagad or Bank.")
		return
	}
	trx := strings.TrimSpace(req.TrxID)
	if len(trx) > 64 {
		badRequest(c, "TrxID must be under 64 characters.")
		return
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = "Verified"
	}
	if status != "Verified" && status != "Pending" {
		badRequest(c, "Payment status must be Verified or Pending.")
		return
	}

	ctx := c.Request.Context()
	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start payment"})
		return
	}
	defer tx.Rollback(ctx)
	q := h.DB.WithTx(tx)
	booking, err := q.LockBookingForUpdate(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch booking"})
		return
	}
	if booking.Status == BookingStatusCancelled {
		c.JSON(http.StatusConflict, gin.H{"error": "Cannot add a payment to a cancelled booking."})
		return
	}

	totalPaid, err := q.SumCommittedPayments(ctx, database.SumCommittedPaymentsParams{BookingID: bookingID})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to calculate paid amount"})
		return
	}
	totalDue := int64(booking.Total) + int64(booking.Extra)
	remaining := totalDue - totalPaid
	if !paymentFits(booking.Total, booking.Extra, totalPaid, req.Amount) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":            "Payment amount exceeds remaining balance",
			"remainingBalance": remaining,
		})
		return
	}

	kind := "Balance"
	if totalPaid == 0 {
		kind = "Deposit"
	}
	if req.Kind != nil && *req.Kind != "" {
		switch *req.Kind {
		case "Payment", "Deposit", "Balance", "Extra":
			kind = *req.Kind
		case "Advance deposit":
			kind = "Deposit"
		default:
			badRequest(c, "Invalid payment kind.")
			return
		}
	}

	payment, err := q.CreatePaymentFull(ctx, database.CreatePaymentFullParams{
		BookingID:  bookingID,
		Amount:     req.Amount,
		Method:     req.Method,
		Kind:       kind,
		TrxID:      trx,
		Status:     status,
		RecordedBy: staffActorID(c),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "This TrxID is already recorded."})
			return
		}
		log.Printf("[Payment] create: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record payment"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to commit payment"})
		return
	}
	logAudit(c, h.DB, "payment.create", "booking", uuidString(bookingID),
		fmt.Sprintf("Recorded %s payment ৳%d by %s for %s (%s)", kind, req.Amount, req.Method, booking.UserName, status),
		map[string]any{"amount": req.Amount, "method": req.Method, "trx_id": trx, "status": status})
	_ = h.DB.LogActivity(c.Request.Context(), fmt.Sprintf("Recorded payment ৳%d for %s", req.Amount, booking.UserName))
	c.JSON(http.StatusCreated, h.paymentResponse(c.Request.Context(), payment))
}
