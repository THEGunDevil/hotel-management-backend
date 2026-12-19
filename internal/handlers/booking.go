package handlers

import (
	"context"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/utils"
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
	"golang.org/x/crypto/bcrypt"
)

type BookingHandler struct {
	DB   *database.Queries
	Pool *pgxpool.Pool
}

func NewBookingHandler(db *database.Queries, pool *pgxpool.Pool) *BookingHandler {
	return &BookingHandler{DB: db, Pool: pool}
}

type CreateBookingRequest struct {
	UserName       string  `json:"user_name" binding:"required"`
	Phone          string  `json:"phone"`
	RoomID         string  `json:"room_id" binding:"required"`
	CheckIn        string  `json:"check_in" binding:"required"`
	CheckOut       string  `json:"check_out" binding:"required"`
	PaymentPlan    string  `json:"payment_plan" binding:"required,oneof='Advance deposit' 'Pay at hotel'"`
	DepositMethod  *string `json:"deposit_method"`
	Website        string  `json:"website"`         // honeypot: real guests leave this empty
	TurnstileToken string  `json:"turnstile_token"` // Cloudflare Turnstile token
}

type UpdateBookingStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=Pending Confirmed Checked-in Checked-out Completed Cancelled"`
}

type CheckOutRequest struct {
	Extra     int32   `json:"extra" binding:"min=0"`
	ExtraNote *string `json:"extra_note"`
}

// CreateBookingResponse is the booking plus whether the guest must verify a
// phone code before the booking reference is shown (PHONE_VERIFICATION=sms).
type CreateBookingResponse struct {
	database.Booking
	VerificationRequired bool `json:"verification_required"`
}

func parseUUIDParam(c *gin.Context, param string) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(c.Param(param))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

const (
	guestHoldSMS = 15 * time.Minute
	guestHoldOff = 24 * time.Hour
)

func (h *BookingHandler) guestRequestTimeout() time.Duration {
	if phoneVerificationSMS() {
		return guestHoldSMS
	}
	return guestHoldOff
}

func (h *BookingHandler) cancelExpired(ctx context.Context) {
	if _, err := h.DB.CancelExpiredGuestBookings(ctx, time.Now().Add(-h.guestRequestTimeout())); err != nil {
		log.Printf("[Booking Cleanup] %v", err)
	}
}

// CancelExpiredGuestBookings is called once at startup and every minute by main.
func (h *BookingHandler) CancelExpiredGuestBookings(ctx context.Context) {
	h.cancelExpired(ctx)
}

func verifyTurnstileForBooking(ctx context.Context, token, remoteIP string) error {
	// Local development without a key: do not block bookings.
	if env("TURNSTILE_SECRET_KEY") == "" {
		return nil
	}
	return VerifyTurnstile(ctx, token, remoteIP)
}

// POST /api/bookings
func (h *BookingHandler) CreateBooking(c *gin.Context) {
	var req CreateBookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()
	h.cancelExpired(ctx)

	if strings.TrimSpace(req.Website) != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Booking request rejected"})
		return
	}
	name := strings.TrimSpace(req.UserName)
	if len(name) < 2 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid guest name"})
		return
	}

	role := c.GetString("userRole")
	isStaff := role == "staff" || role == "admin"
	userIDStr := c.GetString("userID")
	isMember := userIDStr != ""

	// Never trust a user id, role or member phone sent by the client.
	var userID pgtype.UUID
	switch {
	case isStaff:
		req.Phone = normalizePhone(req.Phone)
	case isMember:
		id, ok := currentUserID(c)
		if !ok {
			return
		}
		userID = id
		v, err := h.DB.GetVerification(ctx, id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not check verification"})
			return
		}
		if !v.Email && !v.Phone {
			c.JSON(http.StatusForbidden, gin.H{"error": "verify your email or phone before booking"})
			return
		}
		req.Phone = normalizePhone(c.GetString("userPhone"))
	default:
		req.Phone = normalizePhone(req.Phone)
	}
	if !validPhone(req.Phone) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid phone number"})
		return
	}

	roomUUID, err := uuid.Parse(req.RoomID)
	if err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid roomId UUID"})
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

	// Cheap abuse protection for anonymous guest requests while SMS is off.
	if !isStaff && !isMember && !phoneVerificationSMS() {
		if err := verifyTurnstileForBooking(ctx, req.TurnstileToken, c.ClientIP()); err != nil {
			if errors.Is(err, ErrTurnstileUnavailable) {
				log.Printf("[Turnstile Error] %v | Client IP: %s", err, c.ClientIP())
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"error": "Verification is temporarily unavailable. Please try again.",
				})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "Verification failed. Please try again."})
			return
		}
		count, err := h.DB.CountGuestBookingsByPhoneSince(ctx, req.Phone, time.Now().Add(-time.Hour))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		if count >= 3 {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": "Too many booking requests for this phone number. Please try again later.",
			})
			return
		}
	}

	room, err := h.DB.GetRoomByID(ctx, pgtype.UUID{Bytes: roomUUID, Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room details"})
		return
	}

	if room.Status == "Maintenance" || room.Status == "Cleaning" || room.Status == "Out of service" {
		c.JSON(http.StatusConflict, gin.H{"error": "Room is not available for booking right now"})
		return
	}

	totalAmount := room.Price * nights

	booking, err := h.DB.CreateBooking(ctx, database.CreateBookingParams{
		UserID:        userID,
		UserName:      name,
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

	// Anonymous guest in SMS mode: send a code and hold the room/reference until verified.
	if !isMember && !isStaff && phoneVerificationSMS() {
		code, err := utils.GenerateOTP()
		if err != nil {
			_ = h.DB.DeleteBookingByID(ctx, booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
		if err != nil {
			_ = h.DB.DeleteBookingByID(ctx, booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		if err := h.DB.UpsertBookingOTP(ctx, booking.ID, string(hash), time.Now().Add(otpTTL), 0); err != nil {
			_ = h.DB.DeleteBookingByID(ctx, booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		if err := SendVerificationSMS(ctx, booking.Phone, code); err != nil {
			log.Printf("[Booking OTP Send] deliver: %v", err)
			_ = h.DB.DeleteBookingByID(ctx, booking.ID)
			c.JSON(http.StatusBadGateway, gin.H{"error": "could not send the code, please try again"})
			return
		}
		booking.BookingReference = ""
		c.JSON(http.StatusCreated, CreateBookingResponse{
			Booking:              booking,
			VerificationRequired: true,
		})
		return
	}

	c.JSON(http.StatusCreated, CreateBookingResponse{
		Booking:              booking,
		VerificationRequired: false,
	})
}

// POST /api/bookings/:id/resend-otp
func (h *BookingHandler) ResendBookingOTP(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if !phoneVerificationSMS() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone verification is not available right now"})
		return
	}
	ctx := c.Request.Context()
	h.cancelExpired(ctx)

	booking, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load booking"})
		return
	}
	if booking.UserID.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This booking does not need phone verification"})
		return
	}
	if booking.PhoneVerified {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone number is already verified"})
		return
	}
	if booking.Status != "Pending" {
		c.JSON(http.StatusConflict, gin.H{"error": "This booking request has expired"})
		return
	}

	code, err := utils.GenerateOTP()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	err = h.DB.UpsertBookingOTP(ctx, bookingID, string(hash), time.Now().Add(otpTTL), otpResendCooldown)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "please wait a minute before asking for a new code"})
		return
	}
	if err != nil {
		log.Printf("[Booking OTP Send] save: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	if err := SendVerificationSMS(ctx, booking.Phone, code); err != nil {
		log.Printf("[Booking OTP Send] deliver: %v", err)
		_ = h.DB.DeleteBookingOTPByBookingID(ctx, bookingID)
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not send the code, please try again"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "code sent"})
}

// POST /api/bookings/:id/verify-otp
func (h *BookingHandler) VerifyBookingOTP(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code" binding:"required,len=6,numeric"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enter the 6-digit code"})
		return
	}
	if !phoneVerificationSMS() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone verification is not available right now"})
		return
	}
	ctx := c.Request.Context()
	h.cancelExpired(ctx)

	booking, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}
	if booking.PhoneVerified {
		c.JSON(http.StatusOK, CreateBookingResponse{
			Booking:              booking,
			VerificationRequired: false,
		})
		return
	}
	if booking.UserID.Valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "This booking does not need phone verification"})
		return
	}
	if booking.Status != "Pending" {
		c.JSON(http.StatusConflict, gin.H{"error": "This booking request has expired"})
		return
	}

	hash, used, err := h.DB.UseBookingOTPAttempt(ctx, bookingID, maxOTPAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code expired or too many tries, request a new code"})
		return
	}
	if err != nil {
		log.Printf("[Booking OTP Verify] %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Code)) != nil {
		// 400, not 401: the frontend treats 401 as "not logged in".
		c.JSON(http.StatusBadRequest, gin.H{"error": "wrong code", "attempts_remaining": maxOTPAttempts - used})
		return
	}

	if err := h.DB.MarkBookingPhoneVerified(ctx, bookingID); err != nil {
		log.Printf("[Booking OTP Verify] mark verified: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify"})
		return
	}
	_ = h.DB.DeleteBookingOTPByBookingID(ctx, bookingID)

	updated, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify"})
		return
	}
	c.JSON(http.StatusOK, CreateBookingResponse{
		Booking:              updated,
		VerificationRequired: false,
	})
}

// GET /api/bookings
func (h *BookingHandler) GetBookings(c *gin.Context) {
	ctx := c.Request.Context()
	h.cancelExpired(ctx)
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
// Kept for clients that still send a target status. It uses the same
// transition rules as the dedicated action endpoints.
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

	target := NormalizeBookingStatus(req.Status)
	role := c.GetString("userRole")
	isStaff := role == "admin" || role == "staff"

	if !isStaff {
		if target != BookingStatusCancelled {
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden: insufficient permissions"})
			return
		}
		existing, err := h.DB.GetBookingByID(c.Request.Context(), bookingID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load booking"})
			return
		}
		if !h.canGuestCancel(c, existing) || (existing.Status != BookingStatusPending && existing.Status != BookingStatusConfirmed) {
			c.JSON(http.StatusForbidden, gin.H{"error": "You cannot cancel this booking"})
			return
		}
	}

	updated, err := h.transitionBooking(c.Request.Context(), bookingID, transitionOptions{
		To:      target,
		ActorID: staffActorID(c),
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}
	logAudit(c, h.DB, "booking.status", "booking", uuidString(bookingID),
		fmt.Sprintf("Changed booking %s to %s", updated.BookingReference, updated.Status),
		map[string]any{"to": updated.Status})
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

	extraNote := ""
	if req.ExtraNote != nil {
		extraNote = strings.TrimSpace(*req.ExtraNote)
	}

	checkedOut, err := h.transitionBooking(c.Request.Context(), bookingID, transitionOptions{
		To:        BookingStatusCompleted,
		ActorID:   staffActorID(c),
		Extra:     req.Extra,
		ExtraNote: extraNote,
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}
	logAudit(c, h.DB, "booking.check_out", "booking", uuidString(bookingID),
		fmt.Sprintf("Checked out %s (extra ৳%d)", checkedOut.UserName, req.Extra),
		map[string]any{"extra": req.Extra, "extra_note": extraNote})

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
	ctx := c.Request.Context()
	h.cancelExpired(ctx)
	ref := "#" + strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(req.Reference), "#"))

	bookings, err := h.DB.ListBookingsByPhone(ctx, normalizePhone(req.Phone))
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
