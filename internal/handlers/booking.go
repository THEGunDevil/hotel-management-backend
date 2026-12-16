package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"strings"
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
	UserName      string  `json:"user_name" binding:"required"`
	Phone         string  `json:"phone"`
	RoomID        string  `json:"room_id" binding:"required"`
	CheckIn       string  `json:"check_in" binding:"required"`
	CheckOut      string  `json:"check_out" binding:"required"`
	PaymentPlan   string  `json:"payment_plan" binding:"required,oneof='Advance deposit' 'Pay at hotel'"`
	DepositMethod *string `json:"deposit_method"`
}

type UpdateBookingStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=Pending Confirmed Checked-in Checked-out Cancelled"`
}

type CheckOutRequest struct {
	Extra     int32   `json:"extra" binding:"min=0"`
	ExtraNote *string `json:"extra_note"`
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
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	log.Println(req)
	roomUUID, err := uuid.Parse(req.RoomID)
	if err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid roomId UUID"})
		return
	}

	// Never trust a user id or (for guests) a phone number sent by the client.
	var userID pgtype.UUID
	if role := c.GetString("userRole"); role == "staff" || role == "admin" {
		req.Phone = normalizePhone(req.Phone)
	} else {
		id, ok := currentUserID(c)
		if !ok {
			return
		}
		userID = id
		req.Phone = normalizePhone(c.GetString("userPhone"))
	}
	if !validPhone(req.Phone) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid phone number"})
		return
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
		UserID:        userID,
		UserName:      req.UserName,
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

	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	phone, err := h.verifiedPhone(c, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bookings"})
		return
	}
	bookings, err := h.DB.ListBookingsForUser(ctx, userID, phone)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch bookings"})
		return
	}
	c.JSON(http.StatusOK, bookings)
}

// verifiedPhone returns the user's phone only when it is verified.
func (h *BookingHandler) verifiedPhone(c *gin.Context, userID pgtype.UUID) (string, error) {
	v, err := h.DB.GetVerification(c.Request.Context(), userID)
	if err != nil || !v.Phone {
		return "", err
	}
	return c.GetString("userPhone"), nil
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

	// Context থেকে বর্তমান ইউজারের role ও id নিন (আপনার auth middleware অনুযায়ী key নাম মিলিয়ে নেবেন)
	role, _ := c.Get("userRole")

	isStaff := role == "admin" || role == "staff"

	existing, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load booking"})
		return
	}

	if !isStaff {
		// Guest শুধু নিজের বুকিং এবং শুধুমাত্র "Cancelled" করতে পারবে
		if req.Status != "Cancelled" {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: insufficient permissions"})
			return
		}
		userID, ok := currentUserID(c)
		if !ok {
			return
		}
		phone, err := h.verifiedPhone(c, userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load booking"})
			return
		}
		owns := existing.UserID.Valid && existing.UserID.Bytes == userID.Bytes
		if !owns && (phone == "" || existing.Phone != phone) {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: insufficient permissions"})
			return
		}
		if existing.Status != "Pending" && existing.Status != "Confirmed" {
			c.JSON(http.StatusConflict, gin.H{"error": "This booking can no longer be cancelled"})
			return
		}
	}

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

	switch req.Status {
	case "Checked-in":
		_ = h.DB.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
			ID:     updated.RoomID,
			Status: "Occupied",
		})
	case "Cancelled":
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
// POST /bookings/lookup: phone plus booking reference.
func (h *BookingHandler) LookupGuestBookings(c *gin.Context) {
	var req struct {
		Phone     string `json:"phone" binding:"required"`
		Reference string `json:"booking_reference" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "phone and booking reference are required"})
		return
	}
	ref := "#" + strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(req.Reference), "#"))

	bookings, err := h.DB.ListBookingsByPhone(c.Request.Context(), normalizePhone(req.Phone))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch booking"})
		return
	}
	for _, b := range bookings {
		if b.BookingReference == ref {
			c.JSON(http.StatusOK, gin.H{"booking": b})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "Reservation not found. Check your details."})
}
