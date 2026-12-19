package handlers

import (
	"errors"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"net/mail"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

var allowedRoles = map[string]bool{"guest": true, "staff": true, "admin": true}

func fmtSscan(s string, out *int) (int, error) {
	if strings.TrimSpace(s) == "" {
		return 0, errors.New("empty")
	}
	return fmt.Sscanf(s, "%d", out)
}

func (h *UserHandler) parseUserID(c *gin.Context) (pgtype.UUID, bool) {
	parsed, err := uuid.Parse(c.Param("id"))
	if err != nil {
		badRequest(c, "Invalid user id")
		return pgtype.UUID{}, false
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, true
}

// adminTarget parses :id and blocks admins from acting on their own account.
func (h *UserHandler) adminTarget(c *gin.Context) (pgtype.UUID, database.User, bool) {
	id, ok := h.parseUserID(c)
	if !ok {
		return id, database.User{}, false
	}
	if strings.EqualFold(c.GetString("userID"), c.Param("id")) {
		badRequest(c, "You can't do this to your own account.")
		return id, database.User{}, false
	}
	target, err := h.DB.GetUserByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
			return id, database.User{}, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load user"})
		return id, database.User{}, false
	}
	return id, target, true
}

func (h *UserHandler) ensureNotLastAdmin(c *gin.Context, target database.User) bool {
	if target.Role != "admin" {
		return true
	}
	count, err := h.DB.CountAdmins(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check admin count"})
		return false
	}
	if count <= 1 {
		c.JSON(http.StatusConflict, gin.H{"error": "You can't remove or block the last remaining admin."})
		return false
	}
	return true
}

// GET /admin/users (staff and admin, read only for staff)
func (h *UserHandler) ListUsers(c *gin.Context) {
	page, size, offset := pageParams(c)

	arg := database.ListAdminUsersParams{
		Search:        strings.TrimSpace(c.Query("search")),
		Role:          strings.TrimSpace(c.Query("role")),
		EmailVerified: parseOptionalBool(c.Query("email_verified")),
		PhoneVerified: parseOptionalBool(c.Query("phone_verified")),
		BanFilter:     strings.TrimSpace(c.Query("status")),
		DateFrom:      parseOptionalDate(c.Query("date_from")),
		DateTo:        parseOptionalDate(c.Query("date_to")),
		Sort:          strings.TrimSpace(c.Query("sort")),
		PageLimit:     int32(size),
		PageOffset:    int32(offset),
	}
	rows, err := h.DB.ListAdminUsers(c.Request.Context(), arg)
	if err != nil {
		log.Printf("[Admin] list users: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch users"})
		return
	}
	total, err := h.DB.CountAdminUsers(c.Request.Context(), database.CountAdminUsersParams{
		Search:        arg.Search,
		Role:          arg.Role,
		EmailVerified: arg.EmailVerified,
		PhoneVerified: arg.PhoneVerified,
		BanFilter:     arg.BanFilter,
		DateFrom:      arg.DateFrom,
		DateTo:        arg.DateTo,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to count users"})
		return
	}
	counts, err := h.DB.GetUserCounts(c.Request.Context())
	if err != nil {
		counts = database.GetUserCountsRow{}
	}

	users := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		users = append(users, gin.H{
			"id":               uuidString(r.ID),
			"user_name":        r.UserName,
			"email":            r.Email.String,
			"phone":            r.Phone,
			"avatar_url":       optionalText(r.AvatarUrl),
			"role":             r.Role,
			"email_verified":   r.EmailVerified,
			"phone_verified":   r.PhoneVerified,
			"is_banned":        r.IsBanned,
			"ban_reason":       optionalText(r.BanReason),
			"banned_at":        optionalTime(r.BannedAt),
			"created_at":       r.CreatedAt.Time.Format(dateTimeFormat),
			"booking_count":    r.BookingCount,
			"last_booking_at":  nullableAny(r.LastBookingAt),
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"users": users, "total": total, "page": page, "page_size": size,
		"counts": gin.H{
			"total": counts.Total, "banned": counts.Banned,
			"staff": counts.Staff, "admins": counts.Admins,
		},
	})
}

func nullableAny(v any) any {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case interface{ IsZero() bool }:
		if t.IsZero() {
			return nil
		}
	}
	s := fmt.Sprint(v)
	if s == "" || s == "<nil>" {
		return nil
	}
	return s
}

// GET /admin/users/:id
func (h *UserHandler) GetUserDetail(c *gin.Context) {
	id, ok := h.parseUserID(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	u, err := h.DB.GetAdminUserDetail(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load user"})
		return
	}
	rows, err := h.DB.ListAdminBookingsForUser(ctx, database.ListAdminBookingsForUserParams{
		UserID: u.ID, Phone: u.Phone,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load user bookings"})
		return
	}
	bookings := make([]gin.H, 0, len(rows))
	for _, b := range rows {
		bookings = append(bookings, gin.H{
			"id":                uuidString(b.ID),
			"booking_reference": b.BookingReference,
			"user_name":         b.UserName,
			"phone":             b.Phone,
			"room_id":           uuidString(b.RoomID),
			"room_number":       b.RoomNumber,
			"check_in":          b.CheckIn.Time.Format("2006-01-02"),
			"check_out":         b.CheckOut.Time.Format("2006-01-02"),
			"total":             b.Total,
			"extra":             b.Extra,
			"status":            b.Status,
			"source":            b.Source,
			"created_at":        b.CreatedAt.Time.Format(dateTimeFormat),
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"user": gin.H{
			"id":             uuidString(u.ID),
			"user_name":      u.UserName,
			"email":          u.Email.String,
			"phone":          u.Phone,
			"avatar_url":     optionalText(u.AvatarUrl),
			"role":           u.Role,
			"email_verified": u.EmailVerified,
			"phone_verified": u.PhoneVerified,
			"is_banned":      u.IsBanned,
			"ban_reason":     optionalText(u.BanReason),
			"banned_at":      optionalTime(u.BannedAt),
			"notes":          u.AdminNotes,
			"created_at":     u.CreatedAt.Time.Format(dateTimeFormat),
			"booking_count":  u.BookingCount,
			"total_spent":    u.TotalSpent,
		},
		"bookings": bookings,
	})
}

// GET /admin/users/lookup?q= (staff and admin)
func (h *UserHandler) LookupUsers(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if len(q) > 50 {
		q = q[:50]
	}
	rows, err := h.DB.LookupUsers(c.Request.Context(), q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to search users"})
		return
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{
			"id": uuidString(r.ID), "user_name": r.UserName,
			"email": r.Email.String, "phone": r.Phone, "role": r.Role,
		})
	}
	c.JSON(http.StatusOK, gin.H{"users": out})
}

// POST /admin/users/:id/ban (admin only)
func (h *UserHandler) BanUser(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if !h.ensureNotLastAdmin(c, target) {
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
	logAudit(c, h.DB, "user.ban", "user", uuidString(id),
		fmt.Sprintf("Banned %s (%s)", target.UserName, target.Phone),
		map[string]any{"reason": reason})
	c.JSON(http.StatusOK, gin.H{"message": "User banned"})
}

// POST /admin/users/:id/unban (admin only)
func (h *UserHandler) UnbanUser(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if err := h.DB.UnbanUserByID(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to unban user"})
		return
	}
	logAudit(c, h.DB, "user.unban", "user", uuidString(id),
		fmt.Sprintf("Unbanned %s (%s)", target.UserName, target.Phone), nil)
	c.JSON(http.StatusOK, gin.H{"message": "User unbanned"})
}

// PATCH /admin/users/:id/role (admin only)
func (h *UserHandler) ChangeUserRole(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !allowedRoles[req.Role] {
		badRequest(c, "Role must be guest, staff or admin.")
		return
	}
	if target.Role == "admin" && req.Role != "admin" {
		if !h.ensureNotLastAdmin(c, target) {
			return
		}
	}
	if err := h.DB.UpdateUserRole(c.Request.Context(), database.UpdateUserRoleParams{
		ID: id, Role: req.Role,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to change role"})
		return
	}
	logAudit(c, h.DB, "user.role", "user", uuidString(id),
		fmt.Sprintf("Changed %s from %s to %s", target.UserName, target.Role, req.Role),
		map[string]any{"from": target.Role, "to": req.Role})
	c.JSON(http.StatusOK, gin.H{"message": "Role updated", "role": req.Role})
}

// POST /admin/users/:id/logout (admin only)
func (h *UserHandler) ForceLogoutUser(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if _, err := h.DB.IncrementTokenVersion(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to log user out"})
		return
	}
	logAudit(c, h.DB, "user.logout", "user", uuidString(id),
		fmt.Sprintf("Signed out %s everywhere", target.UserName), nil)
	c.JSON(http.StatusOK, gin.H{"message": "User logged out everywhere"})
}

// POST /admin/users/:id/verify-email (admin only)
func (h *UserHandler) ForceVerifyEmail(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if _, err := h.DB.SetUserEmailVerified(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify email"})
		return
	}
	logAudit(c, h.DB, "user.verify_email", "user", uuidString(id),
		fmt.Sprintf("Marked email verified for %s", target.UserName), nil)
	c.JSON(http.StatusOK, gin.H{"message": "Email marked verified"})
}

// POST /admin/users/:id/verify-phone (admin only)
func (h *UserHandler) ForceVerifyPhone(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if _, err := h.DB.SetUserPhoneVerified(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify phone"})
		return
	}
	logAudit(c, h.DB, "user.verify_phone", "user", uuidString(id),
		fmt.Sprintf("Marked phone verified for %s", target.UserName), nil)
	c.JSON(http.StatusOK, gin.H{"message": "Phone marked verified"})
}

// PUT /admin/users/:id/notes (admin only)
func (h *UserHandler) UpdateUserNotes(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	var req struct {
		Notes string `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "Invalid request body")
		return
	}
	notes := strings.TrimSpace(req.Notes)
	if len(notes) > 1000 {
		badRequest(c, "Notes must be under 1000 characters.")
		return
	}
	if _, err := h.DB.UpdateUserAdminNotes(c.Request.Context(), database.UpdateUserAdminNotesParams{
		ID: id, AdminNotes: notes,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save notes"})
		return
	}
	logAudit(c, h.DB, "user.notes", "user", uuidString(id),
		fmt.Sprintf("Updated notes for %s", target.UserName), nil)
	c.JSON(http.StatusOK, gin.H{"notes": notes})
}

// DELETE /admin/users/:id (admin only, only when the user has no bookings)
func (h *UserHandler) DeleteUser(c *gin.Context) {
	id, target, ok := h.adminTarget(c)
	if !ok {
		return
	}
	if !h.ensureNotLastAdmin(c, target) {
		return
	}
	count, err := h.DB.CountBookingsForUser(c.Request.Context(), database.CountBookingsForUserParams{
		UserID: id, Phone: target.Phone,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check bookings"})
		return
	}
	if count > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "This user has bookings. Ban the account instead.",
			"suggest": "ban",
		})
		return
	}
	if err := h.DB.DeleteUserByID(c.Request.Context(), id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user"})
		return
	}
	logAudit(c, h.DB, "user.delete", "user", uuidString(id),
		fmt.Sprintf("Deleted user %s (%s)", target.UserName, target.Phone), nil)
	c.JSON(http.StatusOK, gin.H{"message": "User deleted"})
}

// POST /admin/staff (admin only)
func (h *UserHandler) CreateStaffUser(c *gin.Context) {
	var req struct {
		UserName string `json:"user_name"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, "Invalid request body")
		return
	}
	name := strings.TrimSpace(req.UserName)
	if len(name) < 2 || len(name) > 100 {
		badRequest(c, "Enter a name between 2 and 100 characters.")
		return
	}
	phone := normalizePhone(req.Phone)
	if !validPhone(phone) {
		badRequest(c, "Enter a valid phone number, like 01711000111.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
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
	if len(req.Password) < 8 || len(req.Password) > 72 {
		badRequest(c, "Password must be 8 to 72 characters.")
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = "staff"
	}
	if role != "staff" && role != "admin" {
		badRequest(c, "Role must be staff or admin.")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create staff account"})
		return
	}
	row, err := h.DB.CreateStaffUser(c.Request.Context(), database.CreateStaffUserParams{
		UserName: name, Phone: phone, PasswordHash: string(hash), Role: role, Email: email,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "Name, phone or email is already used."})
			return
		}
		log.Printf("[Admin] create staff: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create staff account"})
		return
	}
	logAudit(c, h.DB, "staff.create", "user", uuidString(row.ID),
		fmt.Sprintf("Created %s account for %s", role, name), map[string]any{"role": role, "phone": phone})
	c.JSON(http.StatusCreated, gin.H{
		"id": uuidString(row.ID), "user_name": row.UserName,
		"email": row.Email.String, "phone": row.Phone, "role": row.Role,
		"created_at": row.CreatedAt.Time.Format(dateTimeFormat),
	})
}
