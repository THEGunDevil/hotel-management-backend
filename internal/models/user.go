package models

import (
	"time"

	"github.com/google/uuid"
)

type User struct {
	ID           uuid.UUID ` json:"id"`
	UserName     string    `json:"name"`
	Email        string    `json:"email"`
	AvatarUrl    string    `json:"avatar_url"`
	Role         string    `json:"role"`
	Password     string    `json:"-"`
	TokenVersion int32     `json:"-"`
	IsBanned     bool      `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type RegistrationRequest struct {
	UserName       string `json:"user_name" binding:"required"`
	Email          string `json:"email" binding:"required,email"`
	Password       string `json:"password" binding:"required,min=8,max=72"`
	TurnstileToken string `json:"turnstile_token" binding:"required"`
}
type LogInRequest struct {
	Email    string `json:"email" binding:"required,email,max=254"`
	Password string `json:"password" binding:"required,min=8,max=12"`
}

type UserResponse struct {
	UserName  string `json:"user_name"`
	Role      string `json:"role"`
	Email     string `json:"email"`
	AvatarUrl string `json:"avatar_url"`
}
type RecentTests struct {
	WPM             float64   `json:"wpm"`
	Accuracy        float64   `json:"accuracy"`
	DurationSeconds int       `json:"duration_seconds"`
	CreatedAt       time.Time `json:"created_at"`
}
type ProfileResponse struct {
	UserName        string       `json:"user_name"`
	Role            string       `json:"role"`
	Email           string       `json:"email"`
	AvatarUrl       string       `json:"avatar_url"`
	TestCompleted   int16        `json:"test_completed"`
	BestWPM         float64      `json:"best_wpm" binding:"gte=0"`
	AverageAccuracy float64      `json:"average_accuracy" binding:"gte=0"`
	RecentTests     []RecentTest `json:"recent_tests"`
}
