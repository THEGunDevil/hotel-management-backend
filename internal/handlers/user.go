package handlers

import (
	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/models"
	"hotel-management-backend/internal/utils"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

type UserHandler struct {
	DB         *database.Queries // Receives the universal query wrapper
	JWTManager *utils.JWTManager
}

func (h *UserHandler) Register(c *gin.Context) {
	var req models.RegistrationRequest

	// 1. Bind and Validate JSON payload
	err := c.ShouldBindJSON(&req)
	if err != nil {
		log.Printf("[Registration Failed] Input validation error: %v | Client IP: %s", err, c.ClientIP())
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check your registration details and try again."})
		return
	}
	// if err := VerifyTurnstile(c.Request.Context(), req.TurnstileToken, c.ClientIP()); err != nil {
	// 	if errors.Is(err, ErrTurnstileUnavailable) {
	// 		log.Printf("[Turnstile Error] %v | Client IP: %s", err, c.ClientIP())
	// 		c.JSON(http.StatusServiceUnavailable, gin.H{
	// 			"error": "Verification is temporarily unavailable. Please try again.",
	// 		})
	// 		return
	// 	}
	// 	log.Printf("[Registration Failed] Turnstile rejected: %v | Client IP: %s", err, c.ClientIP())
	// 	c.JSON(http.StatusBadRequest, gin.H{"error": "Verification failed. Please try again."})
	// 	return
	// }
	// 2. Hash the password safely using Bcrypt
	// Use bcrypt.DefaultCost (10) for a secure balance between speed and security
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("[Registration Error] Failed to hash password: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal server error"})
		return
	}

	req.Email = normalizeEmail(req.Email)
	req.Phone = normalizePhone(req.Phone)
	if !validPhone(req.Phone) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enter a valid phone number"})
		return
	}

	ctx := c.Request.Context()

	// 3. Create the account, then send the email code right away.
	// If verification cannot be sent, remove the account so no unverified user stays behind.
	err = h.DB.CreateUser(ctx, database.CreateUserParams{
		UserName:     req.UserName,
		Email:        req.Email,
		Phone:        req.Phone,
		PasswordHash: string(hashedPassword),
	})
	if err != nil {
		log.Printf("[DB Error] Failed saving user: %v", err)
		c.JSON(http.StatusConflict, gin.H{"error": "Could not create your account. Check your details or sign in."})
		return
	}
	user, err := h.DB.GetUserByEmailOrPhone(ctx, req.Email)
	if err != nil {
		log.Printf("[Registration Error] Failed to load new user: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not create your account. Please try again."})
		return
	}
	code, err := utils.GenerateOTP()
	if err != nil {
		_ = h.DB.DeleteUserByID(ctx, user.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not create your account. Please try again."})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		_ = h.DB.DeleteUserByID(ctx, user.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not create your account. Please try again."})
		return
	}
	if err := h.DB.UpsertUserOTP(ctx, user.ID, "user_email", string(hash), time.Now().Add(otpTTL), 0); err != nil {
		log.Printf("[Registration Error] Failed to save OTP: %v", err)
		_ = h.DB.DeleteUserByID(ctx, user.ID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not create your account. Please try again."})
		return
	}
	if err := SendVerificationEmail(ctx, user.Email.String, code, int(otpTTL.Minutes())); err != nil {
		log.Printf("[Registration Error] Failed to send verification email: %v", err)
		_ = h.DB.DeleteUserByID(ctx, user.ID)
		c.JSON(http.StatusBadGateway, gin.H{"error": "We could not send your verification code. Please try again."})
		return
	}

	// 4. Send success response (Never return the hashedPassword back to the client)
	c.JSON(http.StatusCreated, gin.H{
		"message":              "User registered successfully",
		"verification_required": true,
	})
}

func (h *UserHandler) LogIn(c *gin.Context) {
	var req models.LogInRequest

	// 1. Bind and Validate JSON payload
	err := c.ShouldBindJSON(&req)
	if err != nil {
		log.Printf("[Login Failed] Input validation error: %v | Client IP: %s", err, c.ClientIP())
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check your login details and try again."})
		return
	}

	req.Identifier = strings.TrimSpace(req.Identifier)
	if strings.Contains(req.Identifier, "@") {
		req.Identifier = normalizeEmail(req.Identifier)
	} else {
		req.Identifier = normalizePhone(req.Identifier)
	}

	// 2. Verify requested password with Hashed password safely using Bcrypt
	user, err := h.DB.GetUserByEmailOrPhone(c.Request.Context(), req.Identifier)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid email or password",
		})
		return
	}
	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid email or password",
		})
		return
	}
	if user.IsBanned {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "Your account has been suspended. Contact the hotel for details.",
		})
		return
	}
	accessToken, err := h.JWTManager.GenerateAccessToken(user.ID.String(), user.Role, user.TokenVersion, user.IsBanned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate access token"})
		return
	}

	refreshToken, err := h.JWTManager.GenerateRefreshToken(user.ID.String(), user.Role, user.TokenVersion, user.IsBanned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate refresh token"})
		return
	}

	// Determine if running on localhost based on Host header
	isLocalhost := strings.Contains(c.Request.Host, "localhost") || strings.Contains(c.Request.Host, "127.0.0.1")
	accessCookie := &http.Cookie{
		Name:     "access_token",
		Value:    accessToken,
		Path:     "/",
		MaxAge:   15 * 60, // 15 minutes
		HttpOnly: true,
		Secure:   !isLocalhost,
		SameSite: http.SameSiteLaxMode,
	}

	if !isLocalhost {
		accessCookie.SameSite = http.SameSiteNoneMode
	}

	http.SetCookie(c.Writer, accessCookie)
	cookie := &http.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken,
		Path:     "/",                  // Ensure cookie is available site-wide
		MaxAge:   3600 * 24 * 7,        // 7 days
		HttpOnly: true,                 // Prevent JavaScript access
		Secure:   !isLocalhost,         // Secure=true in production, false on localhost
		SameSite: http.SameSiteLaxMode, // Default to Lax for compatibility
	}

	// Use SameSite=None for cross-origin requests in production
	if !isLocalhost {
		cookie.SameSite = http.SameSiteNoneMode
	}

	// Avoid setting Domain explicitly unless necessary
	// If backend is on a different domain (e.g., api.himel-s-library.vercel.app), uncomment and set:
	// cookie.Domain = "your-backend-domain.com"

	http.SetCookie(c.Writer, cookie)

	v, _ := h.DB.GetVerification(c.Request.Context(), user.ID)
	c.JSON(http.StatusOK, gin.H{
		"message": "Login successful",
		"user": gin.H{
			"id":             user.ID.String(),
			"user_name":      user.UserName,
			"email":          user.Email,
			"phone":          user.Phone,
			"role":           user.Role,
			"email_verified": v.Email,
			"phone_verified": v.Phone,
		},
	})
}
func (h *UserHandler) Refresh(c *gin.Context) {
	cookie, err := c.Cookie("refresh_token")
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Missing refresh token"})
		return
	}

	claims, err := h.JWTManager.VerifyRefreshToken(cookie)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid refresh token"})
		return
	}
	userIDStr := claims.ID
	version := claims.TokenVersion

	userUUID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid user ID"})
		return
	}

	user, err := h.DB.GetUserByID(c, pgtype.UUID{Bytes: userUUID, Valid: true})
	if err != nil || user.TokenVersion != int32(version) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Token expired or invalid"})
		return
	}

	accessToken, err := h.JWTManager.GenerateAccessToken(userIDStr, user.Role, user.TokenVersion, user.IsBanned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate new access token"})
		return
	}

	refreshToken, err := h.JWTManager.GenerateRefreshToken(userIDStr, user.Role, user.TokenVersion, user.IsBanned)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate refresh token"})
		return
	}

	isLocalhost := strings.Contains(c.Request.Host, "localhost") || strings.Contains(c.Request.Host, "127.0.0.1")

	// 1. Set the new access_token cookie
	accessCookie := &http.Cookie{
		Name:     "access_token",
		Value:    accessToken,
		Path:     "/",
		MaxAge:   15 * 60, // 15 minutes
		HttpOnly: true,
		Secure:   !isLocalhost,
		SameSite: http.SameSiteLaxMode,
	}
	if !isLocalhost {
		accessCookie.SameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, accessCookie)

	// 2. Set the new refresh_token cookie
	refreshTokenCookie := &http.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken,
		Path:     "/",
		MaxAge:   3600 * 24 * 7, // 7 days
		HttpOnly: true,
		Secure:   !isLocalhost,
		SameSite: http.SameSiteLaxMode,
	}
	if !isLocalhost {
		refreshTokenCookie.SameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, refreshTokenCookie)

	// 3. Respond with success JSON (cookies handle the tokens automatically)
	c.JSON(http.StatusOK, gin.H{"message": "Token refreshed successfully"})
}

// LogoutHandler clears the refresh token cookie and invalidates token version
// Replace your existing LogOut with this. Imports stay the same as before.
func (h *UserHandler) LogOut(c *gin.Context) {
	// Determine if running on localhost
	isLocalhost := strings.Contains(c.Request.Host, "localhost") || strings.Contains(c.Request.Host, "127.0.0.1")

	sameSite := http.SameSiteLaxMode
	if !isLocalhost {
		sameSite = http.SameSiteNoneMode
	}

	// 1. Invalidate the token version for security (uses the refresh cookie to find the user)
	if refreshToken, err := c.Cookie("refresh_token"); err == nil {
		if claims, err := h.JWTManager.VerifyRefreshToken(refreshToken); err == nil {
			userUUID, err := uuid.Parse(claims.ID)
			if err != nil {
				log.Printf("Failed to parse user id: %v", err)
			} else if _, err := h.DB.IncrementTokenVersion(
				c.Request.Context(),
				pgtype.UUID{Bytes: userUUID, Valid: true},
			); err != nil {
				// Log error but don't fail logout
				log.Printf("Failed to increment token version: %v", err)
			}
		}
	}

	// 2. Clear BOTH cookies. A cookie is only deleted when the name, path and
	// domain match the ones used at login, so keep these in sync with LogIn.
	for _, name := range []string{"access_token", "refresh_token"} {
		http.SetCookie(c.Writer, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1, // expire immediately
			HttpOnly: true,
			Secure:   !isLocalhost,
			SameSite: sameSite,
		})
	}

	c.JSON(http.StatusOK, gin.H{"message": "Logged out"})
}
func (h *UserHandler) GetUser(c *gin.Context) {
	userID := c.GetString("userID")

	userUUID, err := uuid.Parse(userID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid user ID",
		})
		return
	}

	user, err := h.DB.GetUserByID(
		c,
		pgtype.UUID{
			Bytes: userUUID,
			Valid: true,
		},
	)
	// In your AuthMiddleware or GetUser handler:
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	v, err := h.DB.GetVerification(c.Request.Context(), user.ID)
	if err != nil {
		log.Printf("[GetUser] verification: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load profile"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user": gin.H{
			"id":             user.ID.String(),
			"user_name":      user.UserName,
			"name":           user.UserName,
			"email":          user.Email.String,
			"phone":          user.Phone,
			"role":           user.Role,
			"avatar_url":     user.AvatarUrl.String,
			"email_verified": v.Email,
			"phone_verified": v.Phone,
		},
	})
}
