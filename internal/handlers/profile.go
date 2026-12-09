package handlers

// import (
// 	"net/http"
// 	"hotel-management-backend/internal/models"
// 
// 	"github.com/gin-gonic/gin"
// 	"github.com/google/uuid"
// 	"github.com/jackc/pgx/v5/pgtype"
// )
// 
// func (h *UserHandler) GetProfile(c *gin.Context) {
// 	userID := c.GetString("userID")
// 
// 	userUUID, err := uuid.Parse(userID)
// 	if err != nil {
// 		c.JSON(http.StatusUnauthorized, gin.H{
// 			"error": "Invalid user ID",
// 		})
// 		return
// 	}
// 
// 	dbUserID := pgtype.UUID{
// 		Bytes: userUUID,
// 		Valid: true,
// 	}
// 
// 	profile, err := h.DB.GetUserWithStatsByUserID(
// 		c,
// 		dbUserID,
// 	)
// 	if err != nil {
// 		c.JSON(http.StatusUnauthorized, gin.H{
// 			"error": "Unauthorized",
// 		})
// 		return
// 	}
// 
// 	stats, err := h.DB.GetUserStats(c.Request.Context(), dbUserID)
// 	if err != nil {
// 		c.JSON(http.StatusInternalServerError, gin.H{
// 			"error": "Failed to fetch recent tests",
// 		})
// 		return
// 	}
// 
// 	// Latest 5 tests
// 	limit := min(5, len(stats))
// 	recent := make([]models.RecentTest, 0, limit)
// 
// 	for _, s := range stats[:limit] {
// 		recent = append(recent, models.RecentTest{
// 			WPM:             float64(s.Wpm),
// 			Accuracy:        float64(s.Accuracy),
// 			DurationSeconds: int(s.DurationS),
// 			CreatedAt:       s.CreatedAt.Time,
// 		})
// 	}
// 
// 	// Build response
// 	resp := models.ProfileResponse{
// 		UserName:        profile.UserName,
// 		Role:            profile.Role,
// 		Email:           profile.Email,
// 		AvatarUrl:       profile.AvatarUrl.String,
// 		TestCompleted:   int16(profile.TestCompleted),
// 		BestWPM:         profile.BestWpm,
// 		AverageAccuracy: float64(profile.AverageAccuracy),
// 		RecentTests:     recent,
// 	}
// 
// 	c.JSON(http.StatusOK, gin.H{
// 		"message": "profile sent successfully!",
// 		"profile": resp,
// 	})
// }