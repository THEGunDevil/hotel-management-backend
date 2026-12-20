package handlers

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"hotel-management-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

const (
	otpTTL            = 10 * time.Minute
	otpResendCooldown = 60 * time.Second
	maxOTPAttempts    = 5
)

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// normalizePhone turns "+880 1712-345678" into "01712345678".
func normalizePhone(phone string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)
	return strings.TrimPrefix(digits, "88")
}

func validPhone(phone string) bool {
	return len(phone) == 11 && strings.HasPrefix(phone, "01")
}

type sendOTPRequest struct {
	Channel string `json:"channel" binding:"required,oneof=email phone"`
}

type verifyOTPRequest struct {
	Channel string `json:"channel" binding:"required,oneof=email phone"`
	Code    string `json:"code" binding:"required,len=6,numeric"`
}

func currentUserID(c *gin.Context) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(c.GetString("userID")); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return id, false
	}
	return id, true
}

// POST /otp/send (logged in)
func (h *UserHandler) SendOTP(c *gin.Context) {
	ctx := c.Request.Context()
	var req sendOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "channel must be email or phone"})
		return
	}
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	user, err := h.DB.GetUserByID(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	if req.Channel == "email" && user.Email.String == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no email on this account, use phone"})
		return
	}
	if req.Channel == "phone" && (!phoneVerificationEnabled(ctx, h.DB) || !smsSenderAvailable(smsSenderID(ctx, h.DB))) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "phone verification is not available right now"})
		return
	}

	code, err := utils.GenerateOTP()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(code), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}
	kind := "user_" + req.Channel
	err = h.DB.UpsertUserOTP(ctx, userID, kind, string(hash), time.Now().Add(otpTTL), otpResendCooldown)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "please wait a minute before asking for a new code"})
		return
	}
	if err != nil {
		log.Printf("[OTP Send] save: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to send code"})
		return
	}

	if req.Channel == "email" {
		err = SendVerificationEmail(ctx, user.Email.String, code, int(otpTTL.Minutes()))
	} else {
		err = SendVerificationSMS(ctx, normalizePhone(user.Phone), code, smsSenderID(ctx, h.DB))
		if err != nil {
			recordSMSError(ctx, h.DB, err)
		} else {
			clearSMSError(ctx, h.DB)
		}
	}
	if err != nil {
		log.Printf("[OTP Send] deliver: %v", err)
		_ = h.DB.DeleteUserOTP(ctx, userID, kind) // allow an immediate retry
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not send the code, please try again"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "code sent"})
}

// POST /otp/verify (logged in)
func (h *UserHandler) VerifyOTP(c *gin.Context) {
	ctx := c.Request.Context()
	var req verifyOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enter the 6-digit code"})
		return
	}
	userID, ok := currentUserID(c)
	if !ok {
		return
	}
	kind := "user_" + req.Channel

	hash, used, err := h.DB.UseUserOTPAttempt(ctx, userID, kind, maxOTPAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code expired or too many tries, request a new code"})
		return
	}
	if err != nil {
		log.Printf("[OTP Verify] %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Code)) != nil {
		// 400, not 401: the frontend treats 401 as "not logged in".
		c.JSON(http.StatusBadRequest, gin.H{"error": "wrong code", "attempts_remaining": maxOTPAttempts - used})
		return
	}

	if req.Channel == "email" {
		err = h.DB.MarkUserEmailVerified(ctx, userID)
	} else {
		err = h.DB.MarkUserPhoneVerified(ctx, userID)
	}
	if err != nil {
		log.Printf("[OTP Verify] mark verified: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify"})
		return
	}
	_ = h.DB.DeleteUserOTP(ctx, userID, kind)
	c.JSON(http.StatusOK, gin.H{"message": "verified"})
}
