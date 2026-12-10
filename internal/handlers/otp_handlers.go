package handlers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"hotel-management-backend/internal/database"
	"hotel-management-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

const (
	otpTTL            = 10 * time.Minute
	otpResendCooldown = 30 * time.Second
	maxOTPAttempts    = 5
)

// normalizeEmail must be used EVERYWHERE an email is stored or looked up
// (Register, Login, CreateOTP, VerifyOTP). If Register saves "Me@Mail.com"
// but verify looks up "me@mail.com", the user will never be found.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

type resendOTPRequest struct {
	Email string `json:"email" binding:"required,email"`
}

type verifyOTPRequest struct {
	Email string `json:"email" binding:"required,email"`
	Code  string `json:"code" binding:"required,len=6"`
}

// sendOTP creates a fresh code (replacing any old one), stores only its hash,
// and emails the plain code. Used by Register and by resend.
func (h *UserHandler) sendOTP(ctx context.Context, userID pgtype.UUID, email string) error {
	otpCode, err := utils.GenerateOTP()
	if err != nil {
		return err
	}

	hashedOTP, err := bcrypt.GenerateFromPassword([]byte(otpCode), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := h.DB.DeleteOTPsByUserID(ctx, userID); err != nil {
		return err
	}

	_, err = h.DB.CreateOTP(ctx, database.CreateOTPParams{
		UserID:    userID,
		OtpHash:   string(hashedOTP),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(otpTTL), Valid: true},
	})
	if err != nil {
		return err
	}

	return SendVerificationEmail(ctx, email, otpCode, int(otpTTL.Minutes()))
}

// sendOTPAsync sends the code without making the HTTP response wait for the
// email API. It uses its own context: the request context is cancelled as soon
// as the handler returns, which would abort the send.
func (h *UserHandler) sendOTPAsync(userID pgtype.UUID, email string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := h.sendOTP(ctx, userID, email); err != nil {
			log.Printf("[OTP] failed to send code to %s: %v", email, err)
			return
		}
		log.Printf("[OTP] code sent to %s", email)
	}()
}

// CreateOTP is the public resend endpoint: POST /otp/resend { "email": "..." }
//
// It always answers the same way, whether or not the email is registered, so it
// can't be used to discover which emails have accounts. It also refuses to send
// more than one code per cooldown window, so it can't be used to spam an inbox.
func (h *UserHandler) CreateOTP(c *gin.Context) {
	ctx := c.Request.Context()

	var req resendOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email is required"})
		return
	}

	respond := func() {
		c.JSON(http.StatusOK, gin.H{
			"message":            "If that email is registered, a new code is on its way.",
			"expires_in_minutes": int(otpTTL.Minutes()),
		})
	}

	user, err := h.DB.GetUserByEmail(ctx, pgtype.Text{String: req.Email,Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			respond() // unknown email: same answer, nothing sent
			return
		}
		log.Printf("[OTP Resend] failed to fetch user: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process request"})
		return
	}

	// TODO: if the user is already verified, respond() and return.
	// (Check your sqlc field name/type, e.g. `if user.IsVerified { ... }`.)

	// Cooldown. A code's creation time is its expiry minus the TTL, so this
	// needs no extra column.
	if rec, err := h.DB.GetOTPHashByUserID(ctx, user.ID); err == nil {
		issuedAt := rec.ExpiresAt.Time.Add(-otpTTL)
		if time.Since(issuedAt) < otpResendCooldown {
			respond() // too soon: pretend success, send nothing
			return
		}
	}

	h.sendOTPAsync(user.ID, user.Email.String)
	respond()
}

// VerifyOTP: POST /otp/verify { "email": "...", "code": "123456" }
func (h *UserHandler) VerifyOTP(c *gin.Context) {
	ctx := c.Request.Context()

	var req verifyOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid email and 6-digit code are required"})
		return
	}

	// One message for "no such user", "no code" and "expired", so the response
	// doesn't reveal which emails are registered.
	invalid := func() {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid or expired verification code, please request a new one",
		})
	}
	tooMany := func() {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": "too many failed attempts, please request a new code",
		})
	}

	user, err := h.DB.GetUserByEmail(ctx, pgtype.Text{String: req.Email,Valid: true})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			invalid()
			return
		}
		log.Printf("[OTP Verify] failed to fetch user: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}

	record, err := h.DB.GetOTPHashByUserID(ctx, user.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			invalid()
			return
		}
		log.Printf("[OTP Verify] DB error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}

	if time.Now().After(record.ExpiresAt.Time) {
		invalid()
		return
	}
	if int(record.Attempts) >= maxOTPAttempts {
		tooMany()
		return
	}

	// Count this attempt BEFORE checking the code. The increment is atomic in
	// the database, so many parallel requests can't each get a "free" guess.
	attempts, err := h.DB.IncrementOTPAttempts(ctx, record.ID)
	if err != nil {
		// Fail closed: if we can't count attempts, we don't allow guessing.
		log.Printf("[OTP Verify] failed to increment attempts: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify code"})
		return
	}
	if int(attempts) > maxOTPAttempts {
		tooMany()
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(record.OtpHash), []byte(req.Code)); err != nil {
		remaining := maxOTPAttempts - int(attempts)
		if remaining <= 0 {
			tooMany()
			return
		}
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":              "invalid verification code",
			"attempts_remaining": remaining,
		})
		return
	}

	if err := h.DB.MarkUserEmailVerified(ctx, user.ID); err != nil {
		log.Printf("[OTP Verify] failed to mark %s verified: %v", user.Email, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update verification status"})
		return
	}

	if err := h.DB.DeleteOTPsByUserID(ctx, user.ID); err != nil {
		log.Printf("[OTP Verify] failed to delete used OTP: %v", err)
	}

	c.JSON(http.StatusOK, gin.H{"message": "email verified successfully"})
}
