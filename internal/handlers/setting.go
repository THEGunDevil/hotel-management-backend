package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type SettingHandler struct {
	DB *database.Queries
}

func NewSettingHandler(db *database.Queries) *SettingHandler {
	return &SettingHandler{DB: db}
}

type UpdateSettingsRequest struct {
	HotelName      string `json:"hotelName" binding:"required"`
	Phone          string `json:"phone" binding:"required"`
	Email          string `json:"email" binding:"required,email"`
	Address        string `json:"address" binding:"required"`
	AdminName      string `json:"adminName" binding:"required"`
	AdminEmail     string `json:"adminEmail" binding:"required,email"`
	DepositPercent int32  `json:"depositPercent" binding:"min=0,max=100"`
}

// GET /api/settings
func (h *SettingHandler) GetSettings(c *gin.Context) {
	settings, err := h.DB.GetSettings(c.Request.Context())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Hotel settings not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch settings"})
		return
	}

	c.JSON(http.StatusOK, settings)
}

// PUT /api/settings
func (h *SettingHandler) UpdateSettings(c *gin.Context) {
	var req UpdateSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	updated, err := h.DB.UpdateSettings(c.Request.Context(), database.UpdateSettingsParams{
		HotelName:      req.HotelName,
		Phone:          req.Phone,
		Email:          req.Email,
		Address:        req.Address,
		AdminName:      req.AdminName,
		AdminEmail:     req.AdminEmail,
		DepositPercent: req.DepositPercent,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Settings row (id=1) not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update settings"})
		return
	}

	c.JSON(http.StatusOK, updated)
}