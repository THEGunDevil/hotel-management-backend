package handlers

import (
	"context"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/utils"
	"log"
	"net/http"
	"strconv"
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
	Guests         int     `json:"guests"`
	PaymentPlan    string  `json:"payment_plan" binding:"required,oneof='Advance deposit' 'Pay at hotel'"`
	DepositMethod  *string `json:"deposit_method"`
	Website        string  `json:"website"`         // honeypot: real guests leave this empty
	TurnstileToken string  `json:"turnstile_token"` // Cloudflare Turnstile token
}

type UpdateBookingStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=Pending Confirmed Checked-in Checked-out Completed Cancelled No-show"`
}

type CheckOutRequest struct {
	Extra       int32   `json:"extra" binding:"min=0"`
	ExtraNote   *string `json:"extra_note"`
	SettleLater bool    `json:"settle_later"`
	Waive       bool    `json:"waive"`
	Reason      string  `json:"reason"`
}

// CreateBookingResponse is the booking plus whether the guest must verify a
// phone code before the booking reference is shown (PHONE_VERIFICATION=sms).
type CreateBookingResponse struct {
	database.Booking
	VerificationRequired bool `json:"verification_required"`
}

// BookingResponse adds the display names of the staff/admin who acted on the
// booking. The underlying fields are stored as user IDs.
type BookingResponse struct {
	database.Booking
	CheckedInByName  string `json:"checked_in_by_name,omitempty"`
	CheckedOutByName string `json:"checked_out_by_name,omitempty"`
	CreatedByName    string `json:"created_by_name,omitempty"`
}

func (h *BookingHandler) bookingResponse(ctx context.Context, b database.Booking) BookingResponse {
	r := BookingResponse{Booking: b}
	if b.CheckedInBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, b.CheckedInBy); err == nil {
			r.CheckedInByName = u.UserName
		}
	}
	if b.CheckedOutBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, b.CheckedOutBy); err == nil {
			r.CheckedOutByName = u.UserName
		}
	}
	if b.CreatedBy.Valid {
		if u, err := h.DB.GetUserByID(ctx, b.CreatedBy); err == nil {
			r.CreatedByName = u.UserName
		}
	}
	return r
}

func (h *BookingHandler) bookingResponses(ctx context.Context, bs []database.Booking) []BookingResponse {
	out := make([]BookingResponse, len(bs))
	for i, b := range bs {
		out[i] = h.bookingResponse(ctx, b)
	}
	return out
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

func (h *BookingHandler) guestRequestTimeout(ctx context.Context) time.Duration {
	if phoneVerificationEnabled(ctx, h.DB) {
		return guestHoldSMS
	}
	return guestHoldOff
}

func (h *BookingHandler) cancelExpired(ctx context.Context) {
	if _, err := h.DB.CancelExpiredGuestBookings(ctx, time.Now().Add(-h.guestRequestTimeout(ctx))); err != nil {
		log.Printf("[Booking Cleanup] %v", err)
	}
}

// Release a provisional hold even if the guest disconnected during SMS delivery.
func (h *BookingHandler) releaseUnverifiedHold(id pgtype.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.DB.CancelUnverifiedGuestBooking(ctx, id); err != nil {
		log.Printf("[Booking] failed to release unverified hold: %v", err)
	}
	_ = h.DB.DeleteBookingOTPByBookingID(ctx, id)
}

// CancelExpiredGuestBookings is called once at startup and every minute by main.
func (h *BookingHandler) CancelExpiredGuestBookings(ctx context.Context) {
	h.cancelExpired(ctx)
}

func verifyTurnstileForBooking(ctx context.Context, token, remoteIP string) error {
	// Only skip verification in development when no key is configured.
	if env("TURNSTILE_SECRET_KEY") == "" {
		if strings.EqualFold(env("APP_ENV"), "development") {
			return nil
		}
		return fmt.Errorf("turnstile secret not configured")
	}
	return VerifyTurnstile(ctx, token, remoteIP)
}

// POST /api/bookings
func (h *BookingHandler) CreateBooking(c *gin.Context) {
	var req CreateBookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check your booking details and try again."})
		return
	}

	ctx := c.Request.Context()
	h.cancelExpired(ctx)

	settings, err := h.DB.GetSettings(ctx)
	if err != nil {
		log.Printf("[Booking] settings: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
		return
	}
	phoneVerify := settings.PhoneVerificationEnabled && smsSenderAvailable(settings.SmsSenderID)

	if strings.TrimSpace(req.Website) != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Booking request rejected"})
		return
	}
	name := strings.TrimSpace(req.UserName)
	if len(name) < 2 || len(name) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid guest name"})
		return
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid guest name"})
			return
		}
	}

	role := c.GetString("userRole")
	isStaff := role == "staff" || role == "admin"
	userIDStr := c.GetString("userID")
	isMember := userIDStr != ""
	if !isStaff && !isMember && settings.PhoneVerificationEnabled && !phoneVerify {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Phone verification is temporarily unavailable. Please try again later or contact the hotel."})
		return
	}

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

	today := hotelToday()
	if IsPastDate(checkInTime, today) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "check_in cannot be in the past"})
		return
	}

	nights := int32(checkOutTime.Sub(checkInTime).Hours() / 24)
	if nights < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "checkOut must be at least 1 day after checkIn"})
		return
	}
	if StayTooLong(int(nights), maxStayNights()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "stay is too long"})
		return
	}

	if req.PaymentPlan == "Advance deposit" && !settings.DepositEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Advance deposit is not available right now. Choose pay at hotel."})
		return
	}
	if err := ValidateDepositMethod(req.PaymentPlan, req.DepositMethod); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Cheap abuse protection for anonymous guest requests while SMS is off.
	if !isStaff && !isMember && !phoneVerify {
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

	if req.Guests < 1 {
		req.Guests = 1
	}
	if GuestsOverCapacity(req.Guests, int(room.Capacity)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Too many guests for this room"})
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
		Guests:        int32(req.Guests),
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
	if !isMember && !isStaff && phoneVerify {
		code, err := utils.GenerateOTP()
		if err != nil {
			h.releaseUnverifiedHold(booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
		if err != nil {
			h.releaseUnverifiedHold(booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		if err := h.DB.UpsertBookingOTP(ctx, booking.ID, string(hash), time.Now().Add(otpTTL), 0); err != nil {
			h.releaseUnverifiedHold(booking.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create booking"})
			return
		}
		if err := SendVerificationSMS(ctx, booking.Phone, code, settings.SmsSenderID); err != nil {
			log.Printf("[Booking OTP Send] deliver: %v", err)
			recordSMSError(ctx, h.DB, err)
			h.releaseUnverifiedHold(booking.ID)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "We could not send the verification code. Please try again later or contact the hotel."})
			return
		} else {
			clearSMSError(ctx, h.DB)
			booking.BookingReference = ""
			c.JSON(http.StatusCreated, CreateBookingResponse{
				Booking:              booking,
				VerificationRequired: true,
			})
			return
		}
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
	ctx := c.Request.Context()
	settings, err := h.DB.GetSettings(ctx)
	if err != nil || !settings.PhoneVerificationEnabled || !smsSenderAvailable(settings.SmsSenderID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone verification is not available right now"})
		return
	}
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
	if err := SendVerificationSMS(ctx, booking.Phone, code, settings.SmsSenderID); err != nil {
		log.Printf("[Booking OTP Send] deliver: %v", err)
		recordSMSError(ctx, h.DB, err)
		_ = h.DB.DeleteBookingOTPByBookingID(ctx, bookingID)
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not send the code, please try again"})
		return
	}
	clearSMSError(ctx, h.DB)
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
	ctx := c.Request.Context()
	if !phoneVerificationEnabled(ctx, h.DB) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Phone verification is not available right now"})
		return
	}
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

	if _, err := h.DB.MarkBookingPhoneVerified(ctx, bookingID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusConflict, gin.H{"error": "This booking request has expired or was already verified."})
			return
		}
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
		c.JSON(http.StatusOK, h.bookingResponses(ctx, bookings))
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
	c.JSON(http.StatusOK, h.bookingResponses(ctx, bookings))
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
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid booking status."})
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
	c.JSON(http.StatusOK, h.bookingResponse(c.Request.Context(), updated))
}

// POST /api/bookings/:id/check-out
func (h *BookingHandler) CheckOut(c *gin.Context) {
	bookingID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}

	var req CheckOutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check your booking details and try again."})
		return
	}

	extraNote := ""
	if req.ExtraNote != nil {
		extraNote = strings.TrimSpace(*req.ExtraNote)
	}

	// The balance is calculated while holding the booking lock.
	var balance int64

	checkedOut, err := h.transitionBooking(c.Request.Context(), bookingID, transitionOptions{
		To:          BookingStatusCompleted,
		ActorID:     staffActorID(c),
		Extra:       req.Extra,
		ExtraNote:   extraNote,
		SettleLater: req.SettleLater,
		Waive:       req.Waive,
		Reason:      req.Reason,
		Balance:     &balance,
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}

	// audit log for settle_later/waive
	if balance > 0 {
		if req.Waive {
			logAudit(c, h.DB, "booking.check_out.waive", "booking", uuidString(bookingID),
				fmt.Sprintf("Checked out %s (waived ৳%d: %s)", checkedOut.UserName, balance, strings.TrimSpace(req.Reason)),
				map[string]any{"balance": balance, "reason": strings.TrimSpace(req.Reason)})
		} else if req.SettleLater {
			logAudit(c, h.DB, "booking.check_out.settle_later", "booking", uuidString(bookingID),
				fmt.Sprintf("Checked out %s (settle later ৳%d)", checkedOut.UserName, balance),
				map[string]any{"balance": balance})
		}
	}

	logAudit(c, h.DB, "booking.check_out", "booking", uuidString(bookingID),
		fmt.Sprintf("Checked out %s (extra ৳%d)", checkedOut.UserName, req.Extra),
		map[string]any{"extra": req.Extra, "extra_note": extraNote})
	_ = h.DB.LogActivity(c.Request.Context(), fmt.Sprintf("Checked out %s", checkedOut.UserName))

	c.JSON(http.StatusOK, h.bookingResponse(c.Request.Context(), checkedOut))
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
			c.JSON(http.StatusOK, gin.H{"booking": h.bookingResponse(c.Request.Context(), b)})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "Reservation not found. Check your details."})
}

func hotelLocation() *time.Location {
	tz := env("HOTEL_TIMEZONE")
	if tz == "" {
		tz = "Asia/Dhaka"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func hotelToday() time.Time {
	return hotelCalendarDate(time.Now(), hotelLocation())
}

// Booking dates are parsed as UTC dates. Preserve the hotel's calendar day
// in the same representation when comparing them.
func hotelCalendarDate(now time.Time, location *time.Location) time.Time {
	local := now.In(location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func maxStayNights() int {
	if v := env("MAX_STAY_NIGHTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 30
}

func checkInEarlyDays() int {
	if v := env("CHECK_IN_EARLY_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return 1
}
