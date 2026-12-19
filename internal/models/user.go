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
    ID               string  `json:"id"`
    BookingReference string  `json:"booking_reference"`
    GuestID          *string `json:"guest_id,omitempty"`
    Guest            string  `json:"guest"`
    Phone            string  `json:"phone"`
    RoomID           string  `json:"room_id"`
    CheckIn          string  `json:"check_in"`
    CheckOut         string  `json:"check_out"`
    Total            int     `json:"total"`
    Extra            int     `json:"extra"`
    ExtraNote        string  `json:"extra_note,omitempty"`
    Status           string  `json:"status"`
    PaymentPlan      string  `json:"payment_plan"`
    DepositMethod    *string `json:"deposit_method,omitempty"`
    CreatedAt        string  `json:"created_at,omitempty"`
}

type Payment struct {
	ID        string `json:"id"`
	BookingID string `json:"booking_id"`
	Amount    int    `json:"amount"`
	Method    string `json:"method"` // "Cash" | "Card" | "Mobile Banking"
	Date      string `json:"date"`   // "YYYY-MM-DD"
	Kind      string `json:"kind"`   // "Deposit" | "Balance" | "Extra"
}

type Settings struct {
	HotelName      string `json:"hotel_name"`
	Phone          string `json:"phone"`
	WhatsApp       string `json:"whatsapp"`
	Email          string `json:"email"`
	Address        string `json:"address"`
	MapURL         string `json:"map_url"`
	CheckInTime    string `json:"check_in_time"`
	CheckOutTime   string `json:"check_out_time"`
	Policies       string `json:"policies"`
	FooterText     string `json:"footer_text"`
	HeroTitle      string `json:"hero_title"`
	HeroSubtitle   string `json:"hero_subtitle"`
	Tagline        string `json:"tagline"`
	LocationLabel  string `json:"location_label"`
	FacebookURL    string `json:"facebook_url"`
	InstagramURL   string `json:"instagram_url"`
	Currency       string `json:"currency"` // "BDT"
	AdminName      string `json:"admin_name"`
	AdminEmail     string `json:"admin_email"`
	DepositPercent int    `json:"deposit_percent"`
}
