package middleware

import (
	"context"
	"net/http"

	"hotel-management-backend/internal/database"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"
)

type VerificationLookup interface {
	GetVerification(ctx context.Context, userID pgtype.UUID) (database.Verification, error)
}

// RequireVerified must run after AuthMiddleware. Guests need a verified email
// or phone. Staff and admin are allowed through.
func RequireVerified(db VerificationLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		if role := c.GetString("userRole"); role == "staff" || role == "admin" {
			c.Next()
			return
		}
		var id pgtype.UUID
		if err := id.Scan(c.GetString("userID")); err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		v, err := db.GetVerification(c.Request.Context(), id)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "could not check verification"})
			return
		}
		if !v.Email && !v.Phone {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "verify your email or phone before booking"})
			return
		}
		c.Next()
	}
}
