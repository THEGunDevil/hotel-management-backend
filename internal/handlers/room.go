package handlers

import (
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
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
)

type RoomHandler struct {
	DB *database.Queries
}

func NewRoomHandler(db *database.Queries) *RoomHandler {
	return &RoomHandler{DB: db}
}

var roomStatuses = map[string]bool{
	"Available": true, "Occupied": true, "Cleaning": true,
	"Maintenance": true, "Out of service": true,
}

type RoomInput struct {
	Number      string  `json:"number" binding:"required"`
	Type        string  `json:"type" binding:"required"`
	Capacity    int32   `json:"capacity" binding:"required,min=1"`
	Price       int32   `json:"price" binding:"min=0"`
	Status      string  `json:"status" binding:"required"`
	Description *string `json:"description"`
}

func toNullableText(val *string) pgtype.Text {
	if val == nil || *val == "" {
		return pgtype.Text{Valid: false}
	}
	return pgtype.Text{String: *val, Valid: true}
}

func derefString(val *string) string {
	if val == nil {
		return ""
	}
	return strings.TrimSpace(*val)
}

// GET /api/rooms
func (h *RoomHandler) GetRooms(c *gin.Context) {
	rooms, err := h.DB.ListRooms(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch rooms"})
		return
	}
	if rooms == nil {
		rooms = []database.Room{}
	}
	c.JSON(http.StatusOK, rooms)
}

// GET /api/rooms/available?check_in=2026-12-15&check_out=2026-12-18&guests=2
func (h *RoomHandler) GetAvailableRooms(c *gin.Context) {
	checkInStr := c.Query("check_in")
	checkOutStr := c.Query("check_out")
	guestsStr := c.DefaultQuery("guests", "1")

	if checkInStr == "" || checkOutStr == "" {
		badRequest(c, "checkIn and checkOut query parameters are required (YYYY-MM-DD)")
		return
	}
	checkInTime, err := time.Parse("2006-01-02", checkInStr)
	if err != nil {
		badRequest(c, "Invalid checkIn date format, use YYYY-MM-DD")
		return
	}
	checkOutTime, err := time.Parse("2006-01-02", checkOutStr)
	if err != nil {
		badRequest(c, "Invalid checkOut date format, use YYYY-MM-DD")
		return
	}
	if !checkOutTime.After(checkInTime) {
		badRequest(c, "checkOut must be after checkIn")
		return
	}
	guests, err := strconv.Atoi(guestsStr)
	if err != nil || guests < 1 {
		badRequest(c, "guests must be a positive integer")
		return
	}

	rooms, err := h.DB.ListAvailableRooms(c.Request.Context(), database.ListAvailableRoomsParams{
		Guests:   int32(guests),
		CheckIn:  pgtype.Date{Time: checkInTime, Valid: true},
		CheckOut: pgtype.Date{Time: checkOutTime, Valid: true},
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch available rooms"})
		return
	}
	if rooms == nil {
		rooms = []database.Room{}
	}
	c.JSON(http.StatusOK, rooms)
}

// POST /api/rooms (admin)
func (h *RoomHandler) CreateRoom(c *gin.Context) {
	var req RoomInput
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[Room] bind: %v", err)
		badRequest(c, "Check the room details and try again.")
		return
	}
	if !roomStatuses[req.Status] {
		badRequest(c, "Status must be Available, Occupied, Cleaning, Maintenance or Out of service.")
		return
	}
	number := strings.TrimSpace(req.Number)
	if number == "" || len(number) > 20 {
		badRequest(c, "Enter a room number (up to 20 characters).")
		return
	}
	description := ""
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
		if len(description) > 500 {
			badRequest(c, "Description must be under 500 characters.")
			return
		}
	}
	room, err := h.DB.CreateRoom(c.Request.Context(), database.CreateRoomParams{
		Number:      number,
		Type:        strings.TrimSpace(req.Type),
		Capacity:    req.Capacity,
		Price:       req.Price,
		Status:      req.Status,
		Description: description,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Room number already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create room"})
		return
	}
	logAudit(c, h.DB, "room.create", "room", uuidString(room.ID),
		fmt.Sprintf("Created room %s (%s, ৳%d)", room.Number, room.Type, room.Price), nil)
	c.JSON(http.StatusCreated, room)
}

// PUT /api/rooms/:id (admin). The image is changed only through the image endpoints.
func (h *RoomHandler) UpdateRoom(c *gin.Context) {
	roomUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		badRequest(c, "Invalid room ID")
		return
	}
	var req RoomInput
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("[Room] bind: %v", err)
		badRequest(c, "Check the room details and try again.")
		return
	}
	if !roomStatuses[req.Status] {
		badRequest(c, "Status must be Available, Occupied, Cleaning, Maintenance or Out of service.")
		return
	}
	ctx := c.Request.Context()
	roomID := pgtype.UUID{Bytes: roomUUID, Valid: true}
	old, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room"})
		return
	}
	if old.Status == "Occupied" && req.Status != "Occupied" {
		checkedIn, err := h.DB.HasCheckedInBookingForRoom(ctx, roomID)
		if err == nil && checkedIn {
			c.JSON(http.StatusConflict, gin.H{"error": "Room has a checked-in guest. Check the guest out first."})
			return
		}
	}

	description := ""
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
		if len(description) > 500 {
			badRequest(c, "Description must be under 500 characters.")
			return
		}
	}
	room, err := h.DB.UpdateRoom(ctx, database.UpdateRoomParams{
		ID:          roomID,
		Number:      strings.TrimSpace(req.Number),
		Type:        strings.TrimSpace(req.Type),
		Capacity:    req.Capacity,
		Price:       req.Price,
		Status:      req.Status,
		Description: description,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Room number already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update room"})
		return
	}
	logAudit(c, h.DB, "room.update", "room", uuidString(room.ID),
		fmt.Sprintf("Updated room %s (%s, ৳%d, %s)", room.Number, room.Type, room.Price, room.Status),
		map[string]any{"old_price": old.Price, "new_price": room.Price, "old_status": old.Status, "new_status": room.Status})
	c.JSON(http.StatusOK, room)
}

type roomStatusInput struct {
	Status string `json:"status" binding:"required"`
}

// PATCH /api/rooms/:id/status (staff and admin) — housekeeping status.
func (h *RoomHandler) UpdateRoomStatus(c *gin.Context) {
	roomUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		badRequest(c, "Invalid room ID")
		return
	}
	var req roomStatusInput
	if err := c.ShouldBindJSON(&req); err != nil || !roomStatuses[req.Status] {
		badRequest(c, "Status must be Available, Occupied, Cleaning, Maintenance or Out of service.")
		return
	}
	ctx := c.Request.Context()
	roomID := pgtype.UUID{Bytes: roomUUID, Valid: true}
	room, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room"})
		return
	}
	if room.Status == req.Status {
		c.JSON(http.StatusOK, room)
		return
	}
	if req.Status != "Occupied" {
		checkedIn, err := h.DB.HasCheckedInBookingForRoom(ctx, roomID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check room bookings"})
			return
		}
		if checkedIn {
			c.JSON(http.StatusConflict, gin.H{"error": "Room has a checked-in guest. Check the guest out first."})
			return
		}
	}
	if err := h.DB.UpdateRoomStatus(ctx, database.UpdateRoomStatusParams{
		ID: roomID, Status: req.Status,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update room status"})
		return
	}
	logAudit(c, h.DB, "room.status", "room", uuidString(room.ID),
		fmt.Sprintf("Room %s: %s → %s", room.Number, room.Status, req.Status),
		map[string]any{"from": room.Status, "to": req.Status})
	updated, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": req.Status})
		return
	}
	c.JSON(http.StatusOK, updated)
}

// DELETE /api/rooms/:id (admin)
func (h *RoomHandler) DeleteRoom(c *gin.Context) {
	roomUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		badRequest(c, "Invalid room ID")
		return
	}
	ctx := c.Request.Context()
	roomID := pgtype.UUID{Bytes: roomUUID, Valid: true}

	activeCount, err := h.DB.CountActiveBookingsForRoom(ctx, roomID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check active bookings"})
		return
	}
	if activeCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Cannot delete room with active bookings"})
		return
	}
	room, err := h.DB.GetRoomByID(ctx, roomID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Room not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch room"})
		return
	}
	if err := h.DB.DeleteRoom(ctx, roomID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			c.JSON(http.StatusConflict, gin.H{"error": "Cannot delete room referenced by existing bookings"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete room"})
		return
	}
	// The room is gone in the database. Remove the stored image best-effort.
	if room.ImagePublicID != "" {
		destroyRoomImage(room.ImagePublicID)
	}
	logAudit(c, h.DB, "room.delete", "room", uuidString(room.ID),
		fmt.Sprintf("Deleted room %s", room.Number), nil)
	c.Status(http.StatusNoContent)
}
