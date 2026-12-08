package middleware

import (
	"net/http"
	"strings"
	"typerush/internal/utils/jwt"

	"github.com/gin-gonic/gin"
)

func AuthMiddleware(jwtManager *jwt.JWTManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		var tokenString string

		// 1. httpOnly cookie আগে
		cookieToken, err := c.Cookie("access_token")
		if err == nil && cookieToken != "" {
			tokenString = cookieToken
		} else {
			// 2. cookie না থাকলে Authorization header
			authHeader := c.GetHeader("Authorization")
			if authHeader != "" {
				parts := strings.SplitN(authHeader, " ", 2)
				if len(parts) == 2 && parts[0] == "Bearer" {
					tokenString = parts[1]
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
				"error": err.Error(), // "token has expired" or "invalid token"
			})
			return
		}

		// Banned ইউজার কোনো API call করতে পারবে না
		if claims.IsBanned {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "your account has been banned",
			})
			return
		}

		c.Set("userID", claims.ID)
		c.Set("userRole", claims.Role)
		c.Set("tokenVersion", claims.TokenVersion)
		c.Set("isBanned", claims.IsBanned)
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