package middleware

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func extractToken(c *gin.Context, cookieName string) string {
	// 1. HttpOnly cookie
	if token, err := c.Cookie(cookieName); err == nil {
		if token = strings.TrimSpace(token); token != "" {
			return token
		}
	}

	// 2. Authorization Bearer header
	parts := strings.Fields(c.GetHeader("Authorization"))

	if len(parts) == 2 &&
		strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}

	return ""
}

// UserLookup digunakan untuk memeriksa token_version dan status banned secara real-time dari DB.
type UserLookup interface {
	GetUserByID(ctx context.Context, id pgtype.UUID) (database.User, error)
}

func AuthMiddleware(jwtManager *utils.JWTManager, db UserLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString := extractToken(c, "access_token")
		claims, err := jwtManager.VerifyAccessToken(tokenString)
		if err != nil {
			log.Printf("JWT verify failed: %v", err)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "Invalid or expired token",
			})
			return
		}

		isBanned := claims.IsBanned
		role := claims.Role
		tokenVersion := claims.TokenVersion
		var phone string

		// DB query যুক্ত থাকলে live status ও phone যাচাই করুন
		if db != nil {
			parsedID, err := uuid.Parse(claims.ID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"error": "invalid user id in token",
				})
				return
			}

			user, err := db.GetUserByID(c.Request.Context(), pgtype.UUID{
				Bytes: parsedID,
				Valid: true,
			})

			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
						"error": "user not found",
					})
					return
				}

				log.Printf("Auth database lookup failed: %v", err)

				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"error": "authentication service unavailable",
				})
				return
			}

			if user.TokenVersion != tokenVersion {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"error": "token has been revoked",
				})
				return
			}

			isBanned = user.IsBanned
			role = user.Role
			phone = user.Phone
		}

		if isBanned {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "your account has been banned",
			})
			return
		}

		c.Set("userID", claims.ID)
		c.Set("userRole", role)
		c.Set("userPhone", phone)
		c.Set("tokenVersion", tokenVersion)
		c.Set("isBanned", isBanned)
		log.Printf(
			"Authenticated User | ID: %s | Role: %q | Phone: %q",
			claims.ID,
			role,
			phone,
		)
		c.Next()
	}
}

// OptionalAuthMiddleware sets the auth context when a valid cookie or bearer
// token is present, and continues as an anonymous guest otherwise.
func OptionalAuthMiddleware(jwtManager *utils.JWTManager, db UserLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenString := extractToken(c, "access_token")
		if tokenString == "" {
			c.Next()
			return
		}
		claims, err := jwtManager.VerifyAccessToken(tokenString)
		if err != nil {
			c.Next()
			return
		}
		parsedID, err := uuid.Parse(claims.ID)
		if err != nil {
			c.Next()
			return
		}

		role := claims.Role
		phone := ""
		if db != nil {
			user, err := db.GetUserByID(c.Request.Context(), pgtype.UUID{
				Bytes: parsedID,
				Valid: true,
			})
			if err != nil || user.TokenVersion != claims.TokenVersion {
				c.Next()
				return
			}
			if user.IsBanned {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"error": "your account has been banned",
				})
				return
			}
			role = user.Role
			phone = user.Phone
		}

		c.Set("userID", claims.ID)
		c.Set("userRole", role)
		c.Set("userPhone", phone)
		c.Set("tokenVersion", claims.TokenVersion)
		c.Set("isBanned", false)
		c.Next()
	}
}

// RequireRole: AuthMiddleware-এর পরে বসাতে হবে
func RequireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.GetString("userRole")
		for _, r := range roles {
			if role == r {
				c.Next()
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"error": "forbidden: insufficient permissions",
		})
	}
}
