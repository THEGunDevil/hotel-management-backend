package handlers

import (
	"log"
	"net/http"
	"strconv"
	"strings"
	"typerush/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var allowedRoles = map[string]bool{"user": true, "agent": true, "sys_admin": true}

// Parses :id and blocks admins from acting on themselves.
func (h *UserHandler) adminTarget(c *gin.Context) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return id, false
	}
	if strings.EqualFold(c.GetString("userID"), c.Param("id")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "you can't do this to your own account"})
		return id, false
	}
	return id, true
}

func (h *UserHandler) ListUsers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "10"))
	page = max(page, 1)
	size = min(max(size, 1), 50)

	rows, err := h.DB.ListUsers(c.Request.Context(), database.ListUsersParams{
		Search:     strings.TrimSpace(c.Query("search")),
		Role:       c.Query("role"),
		Status:     c.Query("status"),
		PageLimit:  int32(size),
		PageOffset: int32((page - 1) * size),
	})
	if err != nil {
		log.Printf("[Admin] list users: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}
	counts, err := h.DB.GetUserCounts(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch counts"})
		return
	}

	type item struct {
		ID             string  `json:"id"`
		UserName       string  `json:"user_name"`
		Email          string  `json:"email"`
		AvatarURL      *string `json:"avatar_url"`
		Role           string  `json:"role"`
		IsBanned       bool    `json:"is_banned"`
		BanReason      *string `json:"ban_reason"`
		TestsCompleted int64   `json:"tests_completed"`
		CreatedAt      string  `json:"created_at"`
	}

	users := make([]item, 0, len(rows))
	var total int64
	for _, r := range rows {
		total = r.Total
		it := item{
			ID:             uuid.UUID(r.ID.Bytes).String(),
			UserName:       r.UserName,
			Email:          r.Email,
			Role:           r.Role,
			IsBanned:       r.IsBanned,
			TestsCompleted: r.TestsCompleted,
			CreatedAt:      r.CreatedAt.Time.Format("2006-01-02T15:04:05Z07:00"),
		}
		if r.AvatarUrl.Valid {
			it.AvatarURL = &r.AvatarUrl.String
		}
		if r.BanReason.Valid {
			it.BanReason = &r.BanReason.String
		}
		users = append(users, it)
	}

	c.JSON(http.StatusOK, gin.H{
		"users": users, "total": total, "page": page, "page_size": size,
		"counts": gin.H{"total": counts.Total, "banned": counts.Banned, "staff": counts.Staff},
	})
}

func (h *UserHandler) BanUser(c *gin.Context) {
	id, ok := h.adminTarget(c)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	reason := strings.TrimSpace(req.Reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	if err := h.DB.BanUserByID(c.Request.Context(), database.BanUserByIDParams{
		ID:        id,
		BanReason: pgtype.Text{String: reason, Valid: reason != ""},
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to ban user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "User banned"})
}

func (h *UserHandler) UnbanUser(c *gin.Context) {
	id, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if err := h.DB.UnbanUserByID(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to unban user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "User unbanned"})
}

func (h *UserHandler) ChangeUserRole(c *gin.Context) {
	id, ok := h.adminTarget(c)
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !allowedRoles[req.Role] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid role"})
		return
	}
	if err := h.DB.UpdateUserRole(c.Request.Context(), database.UpdateUserRoleParams{
		ID: id, Role: req.Role,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to change role"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Role updated"})
}

func (h *UserHandler) ForceLogoutUser(c *gin.Context) {
	id, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if _, err := h.DB.IncrementTokenVersion(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log user out"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "User logged out everywhere"})
}

func (h *UserHandler) DeleteUser(c *gin.Context) {
	id, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if err := h.DB.DeleteUserByID(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "User deleted"})
}