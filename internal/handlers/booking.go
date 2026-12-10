package handlers

import (
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type BookingHandler struct {
	DB   *database.Queries
	Pool *pgxpool.Pool
}

func NewBookingHandler(db *database.Queries, pool *pgxpool.Pool) *BookingHandler {
	return &BookingHandler{DB: db, Pool: pool}
}

type CreateBookingRequest struct {
	GuestID       *string `json:"guestId"`
	Guest         string  `json:"guest" binding:"required"`
	Phone         string  `json:"phone" binding:"required"`
	RoomID        string  `json:"roomId" binding:"required"`
	CheckIn       string  `json:"checkIn" binding:"required"`
	CheckOut      string  `json:"checkOut" binding:"required"`
	PaymentPlan   string  `json:"paymentPlan" binding:"required,oneof='Advance deposit' 'Pay at hotel'"`
	DepositMethod *string `json:"depositMethod"`
}

type UpdateBookingStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=Pending Confirmed Checked-in Checked-out Cancelled"`
}

type CheckOutRequest struct {
	Extra     int32   `json:"extra" binding:"min=0"`
	ExtraNote *string `json:"extraNote"`
}

func parseUUIDParam(c *gin.Context, param string) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(c.Param(param))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

// POST /api/bookings
func (h *BookingHandler) CreateBooking(c *gin.Context) {
	var req CreateBookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	roomUUID, err := uuid.Parse(req.RoomID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid roomId UUID"})
		return
	}

	var guestID pgtype.UUID
	if req.GuestID != nil && *req.GuestID != "" {
		parsedGuestID, err := uuid.Parse(*req.GuestID)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid guestId UUID"})
			return
		}
		guestID = pgtype.UUID{Bytes: parsedGuestID, Valid: true}
	}

	checkInTime, err := time.Parse("2006-01-02", req.CheckIn)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid checkIn format, use YYYY-MM-DD"})
		return
	}

	checkOutTime, err := time.Parse("2006-01-02", req.CheckOut)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid checkOut format, use YYYY-MM-DD"})
		return
	}

	nights := int32(checkOutTime.Sub(checkInTime).Hours() / 24)
	if nights < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "checkOut must be at least 1 day after checkIn"})
		return
	}

	if req.PaymentPlan == "Advance deposit" && (req.DepositMethod == nil || *req.DepositMethod == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "depositMethod is required when paymentPlan is Advance deposit"})
		return
	}

	ctx := c.Request.Context()

	room, err := h.DB.GetRoomByID(ctx, pgtype.UUID{Bytes: roomUUID, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room details"})
		return
	}

	if room.Status == "Maintenance" {
		c.JSON(http.StatusConflict, gin.H{"error": "Room is currently under maintenance"})
		return
	}

	totalAmount := room.Price * nights

	booking, err := h.DB.CreateBooking(ctx, database.CreateBookingParams{
		GuestID:       guestID,
		Guest:         req.Guest,
		Phone:         req.Phone,
		RoomID:        pgtype.UUID{Bytes: roomUUID, Valid: true},
		CheckIn:       pgtype.Date{Time: checkInTime, Valid: true},
		CheckOut:      pgtype.Date{Time: checkOutTime, Valid: true},
		Total:         totalAmount,
		Status:        "Pending",
		PaymentPlan:   req.PaymentPlan,
		DepositMethod: toNullableText(req.DepositMethod),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			c.JSON(http.StatusConflict, gin.H{"error": "Room is already booked for the selected dates"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
		return
	}

	c.JSON(http.StatusCreated, booking)
}

// GET /api/bookings
func (h *BookingHandler) GetBookings(c *gin.Context) {
	fmt.Println("🔥 GET BOOKINGS HANDLER HIT")
	fmt.Println("Role:", c.GetString("userRole"))
	fmt.Println("Phone:", c.GetString("userPhone"))
	log.Printf(
		"GetBookings | Role: %q | Phone: %q",
		c.GetString("userRole"),
		c.GetString("userPhone"),
	)

	ctx := c.Request.Context()
	role := c.GetString("userRole")

	if role == "staff" || role == "admin" {
		bookings, err := h.DB.ListAllBookings(ctx)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bookings"})
			return
		}
		if bookings == nil {
			bookings = []database.Booking{}
		}
		c.JSON(http.StatusOK, bookings)
		return
	}

	phone := c.GetString("userPhone")
	if phone == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone number is required"})
		return
	}

	bookings, err := h.DB.ListBookingsByPhone(ctx, phone)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bookings"})
		return
	}
	if bookings == nil {
		bookings = []database.Booking{}
	}
	c.JSON(http.StatusOK, bookings)
}

// PATCH /api/bookings/:id/status
func (h *BookingHandler) SetBookingStatus(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}

	var req UpdateBookingStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	updated, err := h.DB.UpdateBookingStatus(ctx, database.UpdateBookingStatusParams{
		ID:     bookingID,
		Status: req.Status,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update booking status"})
		return
	}

	// Optional room status sync on check-in / cancellation
	if req.Status == "Checked-in" {
		_ = h.DB.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
			ID:     updated.RoomID,
			Status: "Occupied",
		})
	} else if req.Status == "Cancelled" {
		_ = h.DB.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
			ID:     updated.RoomID,
			Status: "Available",
		})
	}

	c.JSON(http.StatusOK, updated)
}

// POST /api/bookings/:id/check-out
func (h *BookingHandler) CheckOut(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}

	var req CheckOutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	existing, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch booking"})
		return
	}

	if existing.Status == "Checked-out" {
		c.JSON(http.StatusConflict, gin.H{"error": "Booking is already checked out"})
		return
	}

	checkedOut, err := h.DB.CheckOutBooking(ctx, database.CheckOutBookingParams{
		ID:        bookingID,
		Extra:     req.Extra,
		ExtraNote: *req.ExtraNote,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to complete check-out"})
		return
	}

	_ = h.DB.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
		ID:     checkedOut.RoomID,
		Status: "Available",
	})

	c.JSON(http.StatusOK, checkedOut)
}
