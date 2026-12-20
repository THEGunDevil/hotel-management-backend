package handlers

import (
	"context"
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func ctxBackground() context.Context { return context.Background() }

var allowedPaymentMethods = map[string]bool{
	"Cash": true, "Card": true, "Mobile Banking": true,
	"bKash": true, "Nagad": true, "Bank": true,
}

var allowedDepositMethods = map[string]bool{
	"Cash": true, "Card": true, "bKash": true, "Nagad": true, "Bank": true,
}

type StaffBookingRequest struct {
	UserName      string  `json:"user_name" binding:"required"`
	Phone         string  `json:"phone"`
	Email         *string `json:"email"`
	UserID        *string `json:"user_id"`
	RoomID        string  `json:"room_id" binding:"required"`
	CheckIn       string  `json:"check_in" binding:"required"`
	CheckOut      string  `json:"check_out" binding:"required"`
	Guests        int     `json:"guests"`
	Source        string  `json:"source"`
	Status        string  `json:"status"`
	Note          *string `json:"note"`
	CheckInNow    bool    `json:"check_in_now"`
	PaymentPlan   string  `json:"payment_plan"`
	AdvanceAmount int32   `json:"advance_amount"`
	AdvanceMethod string  `json:"advance_method"`
	AdvanceTrxID  string  `json:"advance_trx_id"`
}

// POST /bookings/manual (staff and admin). Staff bookings skip OTP, use the
// room price, and are created in one transaction.
func (h *BookingHandler) CreateStaffBooking(c *gin.Context) {
	var req StaffBookingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "Enter the guest name, room and dates.")
		return
	}
	ctx := c.Request.Context()

	name := strings.TrimSpace(req.UserName)
	if len(name) < 2 || len(name) > 100 {
		badRequest(c, "Enter a valid guest name.")
		return
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			badRequest(c, "Enter a valid guest name.")
			return
		}
	}
	phone := normalizePhone(req.Phone)
	if !validPhone(phone) {
		badRequest(c, "Enter a valid phone number.")
		return
	}
	email := ""
	if req.Email != nil {
		email = strings.ToLower(strings.TrimSpace(*req.Email))
	}
	if email != "" {
		if len(email) > 254 {
			badRequest(c, "Email is too long.")
			return
		}
		if _, err := mail.ParseAddress(email); err != nil {
			badRequest(c, "Enter a valid email.")
			return
		}
	}
	note := ""
	if req.Note != nil {
		note = strings.TrimSpace(*req.Note)
	}
	if len(note) > 500 {
		badRequest(c, "Note must be under 500 characters.")
		return
	}
	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = "walk-in"
	}
	if source != "walk-in" && source != "phone" && source != "whatsapp" {
		badRequest(c, "Source must be walk-in, phone or whatsapp.")
		return
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		status = BookingStatusPending
	}
	if status != BookingStatusPending && status != BookingStatusConfirmed {
		badRequest(c, "Initial status must be Pending or Confirmed.")
		return
	}
	if req.CheckInNow {
		status = BookingStatusCheckedIn
	}

	checkInTime, err := time.Parse("2006-01-02", req.CheckIn)
	if err != nil {
		badRequest(c, "Invalid check-in date, use YYYY-MM-DD.")
		return
	}
	checkOutTime, err := time.Parse("2006-01-02", req.CheckOut)
	if err != nil {
		badRequest(c, "Invalid check-out date, use YYYY-MM-DD.")
		return
	}
	today := hotelToday()
	if IsPastDate(checkInTime, today) {
		badRequest(c, "Check-in date cannot be in the past.")
		return
	}
	nights := int32(checkOutTime.Sub(checkInTime).Hours() / 24)
	if nights < 1 {
		badRequest(c, "Check-out must be at least one day after check-in.")
		return
	}
	if StayTooLong(int(nights), maxStayNights()) {
		badRequest(c, "Stay is too long.")
		return
	}

	roomUUID, err := uuid.Parse(req.RoomID)
	if err != nil {
		badRequest(c, "Invalid room.")
		return
	}
	roomID := pgtype.UUID{Bytes: roomUUID, Valid: true}

	// Advance payment checks before starting the transaction.
	advanceMethod := strings.TrimSpace(req.AdvanceMethod)
	advanceTrx := strings.TrimSpace(req.AdvanceTrxID)
	if len(advanceTrx) > 64 {
		badRequest(c, "TrxID must be under 64 characters.")
		return
	}
	if req.AdvanceAmount < 0 {
		badRequest(c, "Advance amount can't be negative.")
		return
	}
	if req.AdvanceAmount > 0 {
		m := advanceMethod
		if err := ValidateDepositMethod("Advance deposit", &m); err != nil {
			badRequest(c, "Choose an advance payment method.")
			return
		}
	}

	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the booking"})
		return
	}
	defer tx.Rollback(ctx)
	q := h.DB.WithTx(tx)

	room, err := q.LockRoomForUpdate(ctx, roomID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room"})
		return
	}
	if req.Guests < 1 {
		req.Guests = 1
	}
	if GuestsOverCapacity(req.Guests, int(room.Capacity)) {
		badRequest(c, fmt.Sprintf("Room %s holds up to %d guests.", room.Number, room.Capacity))
		return
	}
	if req.CheckInNow {
		if room.Status != "Available" {
			c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Room %s is %s and cannot be checked in.", room.Number, room.Status)})
			return
		}
	} else if room.Status == "Maintenance" || room.Status == "Cleaning" || room.Status == "Out of service" {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Room %s is %s and not available for booking.", room.Number, room.Status)})
		return
	}

	checkInDate := pgtype.Date{Time: checkInTime, Valid: true}
	checkOutDate := pgtype.Date{Time: checkOutTime, Valid: true}
	overlap, err := q.RoomHasOverlap(ctx, database.RoomHasOverlapParams{
		RoomID: roomID, CheckOut: checkOutDate, CheckIn: checkInDate,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check room availability"})
		return
	}
	if overlap {
		c.JSON(http.StatusConflict, gin.H{"error": "This room is already booked for those dates."})
		return
	}

	total := room.Price * nights
	if req.AdvanceAmount > total {
		badRequest(c, "Advance payment cannot be more than the total.")
		return
	}

	// Link to an existing user account: explicit choice or matching phone.
	var linkedUser pgtype.UUID
	if req.UserID != nil && strings.TrimSpace(*req.UserID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(*req.UserID))
		if err != nil {
			badRequest(c, "Invalid user.")
			return
		}
		uid := pgtype.UUID{Bytes: parsed, Valid: true}
		if _, err := q.GetUserByID(ctx, uid); err != nil {
			badRequest(c, "The selected user was not found.")
			return
		}
		linkedUser = uid
	} else if u, err := q.GetUserByPhone(ctx, phone); err == nil {
		linkedUser = u.ID
	}

	paymentPlan := "Pay at hotel"
	var depositMethod pgtype.Text
	if req.AdvanceAmount > 0 {
		paymentPlan = "Advance deposit"
		depositMethod = pgtype.Text{String: advanceMethod, Valid: true}
	}

	booking, err := q.CreateStaffBooking(ctx, database.CreateStaffBookingParams{
		UserID:        linkedUser,
		UserName:      name,
		Phone:         phone,
		Email:         toNullableText(&email),
		RoomID:        roomID,
		CheckIn:       checkInDate,
		CheckOut:      checkOutDate,
		Total:         total,
		Status:        status,
		PaymentPlan:   paymentPlan,
		DepositMethod: depositMethod,
		Notes:         note,
		Source:        source,
		CreatedBy:     staffActorID(c),
		Guests:        int32(req.Guests),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			c.JSON(http.StatusConflict, gin.H{"error": "This room is already booked for those dates."})
			return
		}
		log.Printf("[Manual Booking] create: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the booking"})
		return
	}

	if status == BookingStatusCheckedIn {
		if err := q.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
			ID: roomID, Status: "Occupied",
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the room status"})
			return
		}
	}

	if req.AdvanceAmount > 0 {
		if _, err := q.CreatePaymentFull(ctx, database.CreatePaymentFullParams{
			BookingID:  booking.ID,
			Amount:     req.AdvanceAmount,
			Method:     advanceMethod,
			Kind:       "Deposit",
			TrxID:      advanceTrx,
			Status:     "Verified",
			RecordedBy: staffActorID(c),
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				c.JSON(http.StatusConflict, gin.H{"error": "This TrxID is already recorded."})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record the advance payment"})
			return
		}
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the booking"})
		return
	}

	logAudit(c, h.DB, "booking.create", "booking", uuidString(booking.ID),
		fmt.Sprintf("Created booking %s for %s, room %s (%s)", booking.BookingReference, name, room.Number, status),
		map[string]any{"source": source, "status": status, "total": total, "room": room.Number, "advance": req.AdvanceAmount})
	if req.AdvanceAmount > 0 {
		logAudit(c, h.DB, "payment.create", "booking", uuidString(booking.ID),
			fmt.Sprintf("Advance payment ৳%d by %s for %s", req.AdvanceAmount, advanceMethod, name), nil)
	}
	c.JSON(http.StatusCreated, h.bookingResponse(c.Request.Context(), booking))
}
