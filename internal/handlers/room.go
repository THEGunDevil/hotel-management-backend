package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"net/http"
	"strconv"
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

type RoomInput struct {
	Number      string  `json:"number" binding:"required"`
	Type        string  `json:"type" binding:"required"`
	Capacity    int32   `json:"capacity" binding:"required,min=1"`
	Price       int32   `json:"price" binding:"required,min=0"`
	Status      string  `json:"status" binding:"required,oneof=Available Occupied Maintenance"`
	Description *string `json:"description"`
	Image       *string `json:"image"`
}

func toNullableText(val *string) pgtype.Text {
	if val == nil || *val == "" {
		return pgtype.Text{Valid: false}
	}
	return pgtype.Text{String: *val, Valid: true}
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

// GET /api/rooms/available?checkIn=2026-12-15&checkOut=2026-12-18&guests=2
func (h *RoomHandler) GetAvailableRooms(c *gin.Context) {
	checkInStr := c.Query("check_in")
	checkOutStr := c.Query("check_out")
	guestsStr := c.DefaultQuery("guests", "1")

	if checkInStr == "" || checkOutStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "checkIn and checkOut query parameters are required (YYYY-MM-DD)"})
		return
	}

	checkInTime, err := time.Parse("2006-01-02", checkInStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid checkIn date format, use YYYY-MM-DD"})
		return
	}

	checkOutTime, err := time.Parse("2006-01-02", checkOutStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid checkOut date format, use YYYY-MM-DD"})
		return
	}

	if !checkOutTime.After(checkInTime) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "checkOut must be after checkIn"})
		return
	}

	guests, err := strconv.Atoi(guestsStr)
	if err != nil || guests < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "guests must be a positive integer"})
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

// POST /api/rooms
func (h *RoomHandler) CreateRoom(c *gin.Context) {
	var req RoomInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	room, err := h.DB.CreateRoom(c.Request.Context(), database.CreateRoomParams{
		Number:      req.Number,
		Type:        req.Type,
		Capacity:    req.Capacity,
		Price:       req.Price,
		Status:      req.Status,
		Description: *req.Description,
		Image:       *req.Image,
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

	c.JSON(http.StatusCreated, room)
}

// PUT /api/rooms/:id
func (h *RoomHandler) UpdateRoom(c *gin.Context) {
	roomUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid room ID"})
		return
	}

	var req RoomInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	room, err := h.DB.UpdateRoom(c.Request.Context(), database.UpdateRoomParams{
		ID:          pgtype.UUID{Bytes: roomUUID, Valid: true},
		Number:      req.Number,
		Type:        req.Type,
		Capacity:    req.Capacity,
		Price:       req.Price,
		Status:      req.Status,
		Description: *req.Description,
		Image:       *req.Image,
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

	c.JSON(http.StatusOK, room)
}

// DELETE /api/rooms/:id
func (h *RoomHandler) DeleteRoom(c *gin.Context) {
	roomUUID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid room ID"})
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

	// Ensure room exists before deleting
	if _, err := h.DB.GetRoomByID(ctx, roomID); err != nil {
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

	c.Status(http.StatusNoContent)
}