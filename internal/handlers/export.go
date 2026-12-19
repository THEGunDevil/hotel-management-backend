package handlers

import (
	"encoding/csv"
	"fmt"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// exportRowLimit caps one CSV export so a huge table cannot exhaust memory.
const exportRowLimit = 50000

// exportPaging picks the rows to export. "scope=page" exports only the
// current page (page and page_size query params). Anything else exports
// every row that matches the filters.
func exportPaging(c *gin.Context) (limit, offset int32) {
	if c.Query("scope") == "page" {
		_, size, off := pageParams(c)
		return int32(size), int32(off)
	}
	return exportRowLimit, 0
}

// writeCSV sends rows as a UTF-8 CSV file with a BOM, so Excel shows
// Bangla and other non-ASCII text correctly.
func writeCSV(c *gin.Context, filename string, header []string, rows [][]string) {
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	if _, err := c.Writer.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return
	}
	w := csv.NewWriter(c.Writer)
	_ = w.Write(header)
	_ = w.WriteAll(rows)
	w.Flush()
}

// exportText turns nullable database values into plain CSV text.
func exportText(v any) string {
	if v == nil {
		return ""
	}
	s := fmt.Sprint(v)
	if s == "<nil>" {
		return ""
	}
	return s
}

// exportDate keeps only the YYYY-MM-DD part of a timestamp value.
func exportDate(v any) string {
	s := exportText(v)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}

// GET /admin/users/export (staff and admin, same filters as the list)
func (h *UserHandler) ExportUsers(c *gin.Context) {
	limit, offset := exportPaging(c)
	arg := database.ListAdminUsersParams{
		Search:        strings.TrimSpace(c.Query("search")),
		Role:          strings.TrimSpace(c.Query("role")),
		EmailVerified: parseOptionalBool(c.Query("email_verified")),
		PhoneVerified: parseOptionalBool(c.Query("phone_verified")),
		BanFilter:     strings.TrimSpace(c.Query("status")),
		DateFrom:      parseOptionalDate(c.Query("date_from")),
		DateTo:        parseOptionalDate(c.Query("date_to")),
		Sort:          strings.TrimSpace(c.Query("sort")),
		PageLimit:     limit,
		PageOffset:    offset,
	}
	rows, err := h.DB.ListAdminUsers(c.Request.Context(), arg)
	if err != nil {
		log.Printf("[Admin] export users: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to export users"})
		return
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		verified := ""
		if r.EmailVerified {
			verified = "Email"
		}
		if r.PhoneVerified {
			if verified != "" {
				verified += "+"
			}
			verified += "Phone"
		}
		status := "Active"
		if r.IsBanned {
			status = "Banned"
		}
		out = append(out, []string{
			r.UserName,
			r.Email.String,
			r.Phone,
			r.Role,
			verified,
			status,
			exportDate(r.CreatedAt.Time),
			fmt.Sprint(r.BookingCount),
			exportDate(r.LastBookingAt),
		})
	}
	writeCSV(c, "users.csv",
		[]string{"Name", "Email", "Phone", "Role", "Verified", "Status", "Joined", "Bookings", "Last booking"},
		out)
}

// GET /admin/guests-crm/export (staff and admin, same filters as the list)
func (h *ControlHandler) ExportGuestCRM(c *gin.Context) {
	limit, offset := exportPaging(c)
	arg := database.ListGuestCRMParams{
		Search:     strings.TrimSpace(c.Query("search")),
		Filter:     strings.TrimSpace(c.Query("filter")),
		PageOffset: offset,
		PageLimit:  limit,
	}
	rows, err := h.DB.ListGuestCRM(c.Request.Context(), arg)
	if err != nil {
		log.Printf("[CRM] export: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to export guests"})
		return
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		flags := ""
		if r.IsBlacklisted {
			flags = "Blacklisted"
		}
		out = append(out, []string{
			exportText(r.Name),
			r.Phone,
			r.Email,
			fmt.Sprint(r.BookingCount),
			exportDate(r.LastBookingAt),
			fmt.Sprint(r.TotalSpent),
			flags,
		})
	}
	writeCSV(c, "guests.csv",
		[]string{"Guest", "Phone", "Email", "Bookings", "Last booking", "Total spent", "Flags"},
		out)
}

// GET /admin/audit-logs/export (admin only, same filters as the list)
func (h *ControlHandler) ExportAuditLogs(c *gin.Context) {
	limit, offset := exportPaging(c)
	arg := database.ListAuditLogsParams{
		EntityType: strings.TrimSpace(c.Query("entity_type")),
		Actor:      strings.TrimSpace(c.Query("actor")),
		Search:     strings.TrimSpace(c.Query("search")),
		DateFrom:   parseOptionalDate(c.Query("date_from")),
		DateTo:     parseOptionalDate(c.Query("date_to")),
		PageLimit:  limit,
		PageOffset: offset,
	}
	rows, err := h.DB.ListAuditLogs(c.Request.Context(), arg)
	if err != nil {
		log.Printf("[Audit] export: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to export audit log"})
		return
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		actor := strings.TrimSpace(r.ActorName)
		if actor == "" {
			actor = "System"
		}
		if r.ActorRole != "" {
			actor += " (" + r.ActorRole + ")"
		}
		when := ""
		if r.CreatedAt.Valid {
			when = r.CreatedAt.Time.Format(time.RFC3339)
		}
		out = append(out, []string{
			when,
			actor,
			r.Action,
			r.EntityType,
			r.Summary,
		})
	}
	writeCSV(c, "audit-log.csv",
		[]string{"When", "By", "Action", "Area", "Details"},
		out)
}
