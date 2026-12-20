package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type GuestHandler struct {
	DB *database.Queries
}

func NewGuestHandler(db *database.Queries) *GuestHandler {
	return &GuestHandler{DB: db}
}

type GuestInput struct {
	Name    string  `json:"name" binding:"required"`
	Phone   string  `json:"phone" binding:"required"`
	Email   *string `json:"email"`
	Address *string `json:"address"`
}

// GET /api/guests
func (h *GuestHandler) GetGuests(c *gin.Context) {
	guests, err := h.DB.ListGuests(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch guests"})
		return
	}
	if guests == nil {
		guests = []database.Guest{}
	}
	c.JSON(http.StatusOK, guests)
}

// POST /api/guests
func (h *GuestHandler) CreateGuest(c *gin.Context) {
	var req GuestInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check the guest details and try again."})
		return
	}

	guest, err := h.DB.CreateGuest(c.Request.Context(), database.CreateGuestParams{
		Name:    req.Name,
		Phone:   req.Phone,
		Email:   toNullableText(req.Email),
		Address: *req.Address,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "A guest with this phone number already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create guest"})
		return
	}

	c.JSON(http.StatusCreated, guest)
}

// PUT /api/guests/:id
func (h *GuestHandler) UpdateGuest(c *gin.Context) {
	guestID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}

	var req GuestInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check the guest details and try again."})
		return
	}

	updated, err := h.DB.UpdateGuest(c.Request.Context(), database.UpdateGuestParams{
		ID:      guestID,
		Name:    req.Name,
		Phone:   req.Phone,
		Email:   toNullableText(req.Email),
		Address: *req.Address,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Guest not found"})
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Another guest already uses this phone number"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update guest"})
		return
	}

	c.JSON(http.StatusOK, updated)
}
