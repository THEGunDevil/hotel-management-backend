package handlers

import (
	"context"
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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// One booking lifecycle for every page.
//
//	Pending -> Confirmed -> Checked-in -> Completed
//	Pending -> Cancelled
//	Confirmed -> Cancelled
//
// Room status follows the booking:
//
//	Confirmed            -> room stays Available
//	Cancelled            -> room stays as it is
//	Checked-in           -> room becomes Occupied (room must be Available first)
//	Completed (check-out)-> room becomes Available
const (
	BookingStatusPending   = "Pending"
	BookingStatusConfirmed = "Confirmed"
	BookingStatusCheckedIn = "Checked-in"
	BookingStatusCompleted = "Completed"
	BookingStatusCancelled = "Cancelled"
	BookingStatusNoShow    = "No-show"
)

var bookingTransitions = map[string][]string{
	BookingStatusPending:   {BookingStatusConfirmed, BookingStatusCancelled},
	BookingStatusConfirmed: {BookingStatusCheckedIn, BookingStatusCancelled, BookingStatusNoShow},
	BookingStatusCheckedIn: {BookingStatusCompleted},
	BookingStatusCompleted: {},
	BookingStatusCancelled: {},
	BookingStatusNoShow:    {},
}

// NormalizeBookingStatus accepts the old "Checked-out" name and maps it to
// the new "Completed" value.
func NormalizeBookingStatus(s string) string {
	if s == "Checked-out" {
		return BookingStatusCompleted
	}
	return s
}

func canTransitionBooking(from, to string) bool {
	for _, allowed := range bookingTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// BookingTransitionError carries the HTTP status and a clear message.
type BookingTransitionError struct {
	Code    int
	Message string
}

func (e *BookingTransitionError) Error() string { return e.Message }

func conflictError(format string, args ...any) error {
	return &BookingTransitionError{Code: http.StatusConflict, Message: fmt.Sprintf(format, args...)}
}

type transitionOptions struct {
	To          string
	ActorID     pgtype.UUID
	Extra       int32
	ExtraNote   string
	SettleLater bool
	Waive       bool
	Reason      string
	Balance     *int64
}

// transitionBooking is the only place that changes a booking status and the
// matching room status. Both changes happen inside one database transaction.
func (h *BookingHandler) transitionBooking(ctx context.Context, bookingID pgtype.UUID, opts transitionOptions) (database.Booking, error) {
	to := NormalizeBookingStatus(opts.To)

	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		return database.Booking{}, err
	}
	defer tx.Rollback(ctx)

	q := h.DB.WithTx(tx)

	booking, err := q.LockBookingForUpdate(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return database.Booking{}, &BookingTransitionError{Code: http.StatusNotFound, Message: "Booking not found"}
		}
		return database.Booking{}, err
	}

	if !canTransitionBooking(booking.Status, to) {
		return database.Booking{}, conflictError(
			"Cannot change a %s booking to %s.", booking.Status, to,
		)
	}
	// Anonymous website bookings must finish SMS verification when enabled.
	// A provisional hold must not be confirmed while SMS is in flight.
	if (to == BookingStatusConfirmed || to == BookingStatusCheckedIn) &&
		booking.Source == "website" && !booking.UserID.Valid && !booking.PhoneVerified {
		settings, err := q.GetSettings(ctx)
		if err != nil {
			return database.Booking{}, err
		}
		if settings.PhoneVerificationEnabled {
			return database.Booking{}, conflictError("Guest phone verification is required before confirming this booking.")
		}
	}

	if to == BookingStatusCheckedIn {
		room, err := q.LockRoomForUpdate(ctx, booking.RoomID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return database.Booking{}, &BookingTransitionError{Code: http.StatusConflict, Message: "Room not found"}
			}
			return database.Booking{}, err
		}
		if room.Status == "Maintenance" {
			return database.Booking{}, conflictError("Room %s is under maintenance.", room.Number)
		}
		if room.Status != "Available" {
			return database.Booking{}, conflictError(
				"Room %s is %s. Check the guest out or free the room first.", room.Number, room.Status,
			)
		}
	}
	if to == BookingStatusCompleted {
		paid, err := q.SumPaidForBooking(ctx, bookingID)
		if err != nil {
			return database.Booking{}, err
		}
		committed, err := q.SumCommittedPayments(ctx, database.SumCommittedPaymentsParams{BookingID: bookingID})
		if err != nil {
			return database.Booking{}, err
		}
		due := int64(booking.Total) + int64(opts.Extra)
		if committed > due {
			return database.Booking{}, conflictError("Recorded payments exceed the updated total.")
		}
		balance := due - paid
		if opts.Balance != nil {
			*opts.Balance = balance
		}
		if balance > 0 && opts.Waive && strings.TrimSpace(opts.Reason) == "" {
			return database.Booking{}, &BookingTransitionError{Code: http.StatusBadRequest, Message: "reason is required when waiving balance"}
		}
		if balance > 0 && !opts.Waive && !opts.SettleLater {
			return database.Booking{}, conflictError("Outstanding balance: ৳%d.", balance)
		}
	}

	var updated database.Booking
	switch to {
	case BookingStatusConfirmed:
		updated, err = q.ConfirmBookingRow(ctx, bookingID)
	case BookingStatusCancelled:
		updated, err = q.CancelBookingRow(ctx, bookingID)
	case BookingStatusNoShow:
		updated, err = q.MarkBookingNoShowRow(ctx, bookingID)
	case BookingStatusCheckedIn:
		updated, err = q.CheckInBookingRow(ctx, database.CheckInBookingRowParams{
			ID:          bookingID,
			CheckedInBy: opts.ActorID,
		})
		if err == nil {
			err = q.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
				ID:     booking.RoomID,
				Status: "Occupied",
			})
		}
	case BookingStatusCompleted:
		updated, err = q.CompleteBookingRow(ctx, database.CompleteBookingRowParams{
			ID:           bookingID,
			Extra:        opts.Extra,
			ExtraNote:    opts.ExtraNote,
			CheckedOutBy: opts.ActorID,
		})
		if err == nil {
			err = q.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
				ID:     booking.RoomID,
				Status: "Available",
			})
		}
	default:
		return database.Booking{}, &BookingTransitionError{Code: http.StatusBadRequest, Message: "Invalid booking status"}
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			return database.Booking{}, conflictError("This room is already booked for those dates.")
		}
		return database.Booking{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return database.Booking{}, err
	}
	return updated, nil
}

func writeBookingError(c *gin.Context, err error) {
	var te *BookingTransitionError
	if errors.As(err, &te) {
		c.JSON(te.Code, gin.H{"error": te.Message})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update the booking"})
}

// staffActorID reads the signed-in staff member id from the auth context.
func staffActorID(c *gin.Context) pgtype.UUID {
	var id pgtype.UUID
	_ = id.Scan(c.GetString("userID"))
	return id
}

func bookingIDFromContext(c *gin.Context) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID format"})
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

// checkStaffCancelOrGuestCancel returns the booking when the caller may cancel it.
func (h *BookingHandler) canGuestCancel(c *gin.Context, existing database.Booking) bool {
	userID, ok := currentUserID(c)
	if !ok {
		return false
	}
	owns := existing.UserID.Valid && existing.UserID.Bytes == userID.Bytes
	if owns {
		return true
	}
	phone, err := h.verifiedPhone(c, userID)
	if err != nil || phone == "" {
		return false
	}
	return existing.Phone == phone
}

// POST /bookings/:id/confirm (staff/admin)
func (h *BookingHandler) ConfirmBooking(c *gin.Context) {
	bookingID, ok := bookingIDFromContext(c)
	if !ok {
		return
	}
	updated, err := h.transitionBooking(c.Request.Context(), bookingID, transitionOptions{
		To:      BookingStatusConfirmed,
		ActorID: staffActorID(c),
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}
	logAudit(c, h.DB, "booking.confirm", "booking", uuidString(bookingID),
		fmt.Sprintf("Confirmed booking %s", updated.BookingReference), nil)
	_ = h.DB.LogActivity(c.Request.Context(), fmt.Sprintf("Confirmed booking %s", updated.BookingReference))
	c.JSON(http.StatusOK, h.bookingResponse(c.Request.Context(), updated))
}

// POST /bookings/:id/check-in (staff/admin)
func (h *BookingHandler) CheckInBooking(c *gin.Context) {
	bookingID, ok := bookingIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	booking, err := h.DB.GetBookingByID(ctx, bookingID)
	if err == nil {
		today := hotelToday()
		allowed := booking.CheckIn.Time.AddDate(0, 0, -checkInEarlyDays())
		if today.Before(allowed) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Cannot check in more than allowed days before check-in date"})
			return
		}
	}
	updated, err := h.transitionBooking(ctx, bookingID, transitionOptions{
		To:      BookingStatusCheckedIn,
		ActorID: staffActorID(c),
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}
	logAudit(c, h.DB, "booking.check_in", "booking", uuidString(bookingID),
		fmt.Sprintf("Checked in booking %s (%s)", updated.BookingReference, updated.UserName), nil)
	_ = h.DB.LogActivity(c.Request.Context(), fmt.Sprintf("Checked in %s (room %s)", updated.UserName, ""))
	c.JSON(http.StatusOK, h.bookingResponse(c.Request.Context(), updated))
}

// POST /bookings/:id/cancel (staff/admin or the guest who owns the booking)
func (h *BookingHandler) CancelBooking(c *gin.Context) {
	bookingID, ok := bookingIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	existing, err := h.DB.GetBookingByID(ctx, bookingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Booking not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load booking"})
		return
	}

	role := c.GetString("userRole")
	isStaff := role == "admin" || role == "staff"
	if !isStaff {
		if !h.canGuestCancel(c, existing) || (existing.Status != BookingStatusPending && existing.Status != BookingStatusConfirmed) {
			c.JSON(http.StatusForbidden, gin.H{"error": "You cannot cancel this booking"})
			return
		}
	}

	updated, err := h.transitionBooking(ctx, bookingID, transitionOptions{
		To:      BookingStatusCancelled,
		ActorID: staffActorID(c),
	})
	if err != nil {
		writeBookingError(c, err)
		return
	}
	logAudit(c, h.DB, "booking.cancel", "booking", uuidString(bookingID),
		fmt.Sprintf("Cancelled booking %s (%s)", updated.BookingReference, updated.UserName), nil)
	c.JSON(http.StatusOK, h.bookingResponse(c.Request.Context(), updated))
}

// WalkInCheckInRequest creates a booking that is already checked in.
type WalkInCheckInRequest struct {
	UserName      string  `json:"user_name" binding:"required"`
	Phone         string  `json:"phone"`
	RoomID        string  `json:"room_id" binding:"required"`
	CheckIn       string  `json:"check_in" binding:"required"`
	CheckOut      string  `json:"check_out" binding:"required"`
	Guests        int     `json:"guests"`
	PaymentPlan   string  `json:"payment_plan" binding:"required,oneof='Advance deposit' 'Pay at hotel'"`
	DepositMethod *string `json:"deposit_method"`
}

// POST /bookings/walk-in (staff/admin): one call creates a Checked-in booking
// and marks the room Occupied in the same transaction.
func (h *BookingHandler) WalkInCheckIn(c *gin.Context) {
	var req WalkInCheckInRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Println(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check your booking details and try again."})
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
	phone := normalizePhone(req.Phone)
	if !validPhone(phone) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter a valid phone number"})
		return
	}

	roomUUID, err := uuid.Parse(req.RoomID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid roomId UUID"})
		return
	}

	checkInTime, err := time.Parse("2006-01-02", req.CheckIn)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid check-in format, use YYYY-MM-DD"})
		return
	}
	checkOutTime, err := time.Parse("2006-01-02", req.CheckOut)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid check-out format, use YYYY-MM-DD"})
		return
	}
	today := hotelToday()
	if !checkInTime.Equal(today) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Walk-in check-in date must be today"})
		return
	}
	nights := int32(checkOutTime.Sub(checkInTime).Hours() / 24)
	if nights < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check-out must be at least 1 day after check-in"})
		return
	}
	if int(nights) > maxStayNights() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Stay is too long"})
		return
	}
	if req.PaymentPlan == "Advance deposit" && (req.DepositMethod == nil || *req.DepositMethod == "") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "deposit_method is required when payment_plan is Advance deposit"})
		return
	}
	if req.DepositMethod != nil && *req.DepositMethod != "" && !allowedDepositMethods[*req.DepositMethod] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "deposit_method must be Cash, Card, bKash, Nagad or Bank"})
		return
	}

	ctx := c.Request.Context()
	roomID := pgtype.UUID{Bytes: roomUUID, Valid: true}

	tx, err := h.Pool.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the walk-in booking"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room details"})
		return
	}
	if room.Status == "Maintenance" {
		c.JSON(http.StatusConflict, gin.H{"error": "Room is under maintenance"})
		return
	}
	if room.Status != "Available" {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("Room %s is %s and cannot be used for a walk-in.", room.Number, room.Status)})
		return
	}
	if req.Guests < 1 {
		req.Guests = 1
	}
	if int32(req.Guests) > room.Capacity {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Room %s holds up to %d guests.", room.Number, room.Capacity)})
		return
	}

	booking, err := q.CreateWalkInBooking(ctx, database.CreateWalkInBookingParams{
		UserName:      name,
		Phone:         phone,
		RoomID:        roomID,
		CheckIn:       pgtype.Date{Time: checkInTime, Valid: true},
		CheckOut:      pgtype.Date{Time: checkOutTime, Valid: true},
		Total:         room.Price * nights,
		PaymentPlan:   req.PaymentPlan,
		DepositMethod: toNullableText(req.DepositMethod),
		CheckedInBy:   staffActorID(c),
		Guests:        int32(req.Guests),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23P01" {
			c.JSON(http.StatusConflict, gin.H{"error": "Room is already booked for the selected dates"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the walk-in booking"})
		return
	}

	if err := q.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
		ID:     roomID,
		Status: "Occupied",
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update the room status"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create the walk-in booking"})
		return
	}
	logAudit(c, h.DB, "booking.walk_in", "booking", uuidString(booking.ID),
		fmt.Sprintf("Walk-in check-in %s for %s, room %s", booking.BookingReference, name, room.Number),
		map[string]any{"room": room.Number, "total": booking.Total})

	c.JSON(http.StatusCreated, h.bookingResponse(c.Request.Context(), booking))
}
