package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PaymentHandler struct {
	DB   *database.Queries
	Pool *pgxpool.Pool
}

func NewPaymentHandler(db *database.Queries, pool *pgxpool.Pool) *PaymentHandler {
	return &PaymentHandler{DB: db, Pool: pool}
}

type AddPaymentRequest struct {
	Amount int32   `json:"amount" binding:"required,gt=0"`
	Method string  `json:"method" binding:"required"`
	Kind   *string `json:"kind"`
}

// GET /api/payments
func (h *PaymentHandler) GetPayments(c *gin.Context) {
	payments, err := h.DB.ListPayments(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch payments"})
		return
	}
	if payments == nil {
		payments = []database.Payment{}
	}
	c.JSON(http.StatusOK, payments)
}

// POST /api/bookings/:id/payments
func (h *PaymentHandler) AddPayment(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}

	var req AddPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	booking, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch booking"})
		return
	}

	totalPaid, err := h.DB.SumPaidForBooking(ctx, bookingID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to calculate paid amount"})
		return
	}

	extraAmount := booking.Extra
	totalDue := booking.Total + extraAmount
	remaining := totalDue - totalPaid

	if req.Amount > remaining {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":           "Payment amount exceeds remaining balance",
			"remainingBalance": remaining,
		})
		return
	}

	kind := "Payment"
	if req.Kind != nil && *req.Kind != "" {
		kind = *req.Kind
	} else if totalPaid == 0 && booking.PaymentPlan == "Advance deposit" {
		kind = "Advance deposit"
	}

	payment, err := h.DB.CreatePayment(ctx, database.CreatePaymentParams{
		BookingID: bookingID,
		Amount:    req.Amount,
		Method:    req.Method,
		Kind:      kind,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record payment"})
		return
	}

	c.JSON(http.StatusCreated, payment)
}