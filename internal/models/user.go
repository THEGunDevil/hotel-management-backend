package models

import (
	"time"

	"github.com/google/uuid"
)

type RegistrationRequest struct {
	UserName string `json:"user_name" binding:"required"`
	Phone    string `json:"phone" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=8,max=72"`
	// TurnstileToken string `json:"turnstile_token" binding:"required"`
}
type LogInRequest struct {
    Identifier string `json:"identifier" binding:"required,max=254"`
    Password   string `json:"password" binding:"required,min=8,max=72"`
}
type User struct {
	ID           uuid.UUID ` json:"_"`
	UserName     string    `json:"name"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	AvatarUrl    string    `json:"avatar_url"`
	Role         string    `json:"role"`
	Password     string    `json:"-"`
	TokenVersion int32     `json:"-"`
	IsBanned     bool      `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type Room struct {
	ID          string `json:"id"`
	Number      string `json:"number"`
	Type        string `json:"type"`
	Capacity    int    `json:"capacity"`
	Price       int    `json:"price"`
	Status      string `json:"status"` // "Available" | "Occupied" | "Maintenance"
	Description string `json:"description"`
	Image       string `json:"image"`
}

type Guest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Address string `json:"address"`
}

type Booking struct {
	ID            string  `json:"id"`
	GuestID       *string `json:"guestId,omitempty"`
	Guest         string  `json:"guest"`
	Phone         string  `json:"phone"`
	RoomID        string  `json:"roomId"`
	CheckIn       string  `json:"checkIn"`  // "YYYY-MM-DD"
	CheckOut      string  `json:"checkOut"` // "YYYY-MM-DD"
	Total         int     `json:"total"`
	Extra         int     `json:"extra"`
	ExtraNote     string  `json:"extraNote,omitempty"`
	Status        string  `json:"status"`      // "Pending" | "Confirmed" | "Checked-in" | "Checked-out" | "Cancelled"
	PaymentPlan   string  `json:"paymentPlan"` // "Advance deposit" | "Pay at hotel"
	DepositMethod *string `json:"depositMethod,omitempty"`
	CreatedAt     string  `json:"createdAt,omitempty"`
}

type Payment struct {
	ID        string `json:"id"`
	BookingID string `json:"bookingId"`
	Amount    int    `json:"amount"`
	Method    string `json:"method"` // "Cash" | "Card" | "Mobile Banking"
	Date      string `json:"date"`   // "YYYY-MM-DD"
	Kind      string `json:"kind"`   // "Deposit" | "Balance" | "Extra"
}

type Settings struct {
	HotelName      string `json:"hotelName"`
	Phone          string `json:"phone"`
	Email          string `json:"email"`
	Address        string `json:"address"`
	Currency       string `json:"currency"` // "BDT"
	AdminName      string `json:"adminName"`
	AdminEmail     string `json:"adminEmail"`
	DepositPercent int    `json:"depositPercent"`
}
