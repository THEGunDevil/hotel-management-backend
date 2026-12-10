package middleware

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// UserLookup দিয়ে token_version ও is_banned রিয়েল-টাইমে DB থেকে যাচাই করা যায়।
type UserLookup interface {
	GetUserByID(ctx context.Context, id pgtype.UUID) (database.User, error)
}

func AuthMiddleware(jwtManager *utils.JWTManager, db UserLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		        fmt.Println("🔥 AUTH MIDDLEWARE HIT:", c.Request.Method, c.Request.URL.Path)
		var tokenString string

		// 1. httpOnly cookie আগে
		if cookieToken, err := c.Cookie("access_token"); err == nil && cookieToken != "" {
			tokenString = cookieToken
		} else {
			// 2. cookie না থাকলে Authorization header
			authHeader := c.GetHeader("Authorization")
			if authHeader != "" {
				parts := strings.SplitN(authHeader, " ", 2)
				if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && strings.TrimSpace(parts[1]) != "" {
					tokenString = strings.TrimSpace(parts[1])
				}
			}
		}

		if tokenString == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "unauthorized: missing token",
			})
			return
		}

		claims, err := jwtManager.VerifyAccessToken(tokenString)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": err.Error(),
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
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"error": "user not found",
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
