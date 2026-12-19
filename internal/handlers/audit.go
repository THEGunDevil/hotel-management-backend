package handlers

import (
	"encoding/json"
	"hotel-management-backend/internal/database"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// logAudit writes one audit row for a change made by the signed-in user.
// Audit failures never fail the main request; they are only logged.
func logAudit(c *gin.Context, q *database.Queries, action, entityType, entityID, summary string, details map[string]any) {
	if q == nil {
		return
	}
	actorID := staffActorID(c)
	actorName := ""
	role := c.GetString("userRole")
	if actorID.Valid {
		if u, err := q.GetUserByID(c.Request.Context(), actorID); err == nil {
			actorName = u.UserName
		}
	}
	encoded := []byte("{}")
	if details != nil {
		if b, err := json.Marshal(details); err == nil {
			encoded = b
		}
	}
	if len(summary) > 500 {
		summary = summary[:500]
	}
	if err := q.InsertAuditLog(c.Request.Context(), database.InsertAuditLogParams{
		ActorID:    actorID,
		ActorName:  actorName,
		ActorRole:  role,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		Summary:    summary,
		Details:    encoded,
	}); err != nil {
		log.Printf("[Audit] could not write %s %s: %v", action, entityID, err)
	}
}

const dateTimeFormat = "2006-01-02T15:04:05Z07:00"

func uuidString(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
}

func optionalText(t pgtype.Text) *string {
	if !t.Valid || t.String == "" {
		return nil
	}
	s := t.String
	return &s
}

func optionalTime(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.Format(time.RFC3339)
}

func parseOptionalDate(s string) pgtype.Date {
	s = strings.TrimSpace(s)
	if s == "" {
		return pgtype.Date{}
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: t, Valid: true}
}

func parseOptionalBool(s string) pgtype.Bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes":
		return pgtype.Bool{Bool: true, Valid: true}
	case "false", "0", "no":
		return pgtype.Bool{Bool: false, Valid: true}
	default:
		return pgtype.Bool{}
	}
}

func pageParams(c *gin.Context) (page, size, offset int) {
	page = 1
	size = 10
	if v, err := parsePositiveInt(c.Query("page")); err == nil {
		page = v
	}
	if v, err := parsePositiveInt(c.Query("page_size")); err == nil {
		size = v
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if size > 100 {
		size = 100
	}
	return page, size, (page - 1) * size
}

func parsePositiveInt(s string) (int, error) {
	var n int
	if _, err := fmtSscan(s, &n); err != nil {
		return 0, err
	}
	return n, nil
}

func badRequest(c *gin.Context, msg string) {
	c.JSON(http.StatusBadRequest, gin.H{"error": msg})
}
