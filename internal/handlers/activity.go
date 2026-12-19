package handlers

import (
	"hotel-management-backend/internal/database"
	"net/http"

	"github.com/gin-gonic/gin"
)

type ActivityHandler struct {
	DB *database.Queries
}

func NewActivityHandler(db *database.Queries) *ActivityHandler {
	return &ActivityHandler{DB: db}
}

// GET /api/activities
func (h *ActivityHandler) GetActivities(c *gin.Context) {
	activities, err := h.DB.ListRecentActivities(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch activities"})
		return
	}
	if activities == nil {
		activities = []string{}
	}

	c.JSON(http.StatusOK, activities)
}