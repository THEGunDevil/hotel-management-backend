package handlers

import (
	"errors"
	"hotel-management-backend/internal/database"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type SettingHandler struct {
	DB *database.Queries
}

func NewSettingHandler(db *database.Queries) *SettingHandler {
	return &SettingHandler{DB: db}
}

type UpdateSettingsRequest struct {
	HotelName                string `json:"hotel_name"`
	Phone                    string `json:"phone"`
	WhatsApp                 string `json:"whatsapp"`
	Email                    string `json:"email"`
	Address                  string `json:"address"`
	MapURL                   string `json:"map_url"`
	CheckInTime              string `json:"check_in_time"`
	CheckOutTime             string `json:"check_out_time"`
	Policies                 string `json:"policies"`
	FooterText               string `json:"footer_text"`
	HeroTitle                string `json:"hero_title"`
	HeroSubtitle             string `json:"hero_subtitle"`
	Tagline                  string `json:"tagline"`
	LocationLabel            string `json:"location_label"`
	FacebookURL              string `json:"facebook_url"`
	InstagramURL             string `json:"instagram_url"`
	AdminName                string `json:"admin_name"`
	AdminEmail               string `json:"admin_email"`
	DepositPercent           int32  `json:"deposit_percent"`
	DepositEnabled           *bool  `json:"deposit_enabled"`
	PhoneVerificationEnabled *bool  `json:"phone_verification_enabled"`
	ShowLanguageToggle       *bool  `json:"show_language_toggle"`
	SmsSenderID              string `json:"sms_sender_id"`
}

// PublicSettings is the read-only subset shown on the public website.
// It never contains admin or internal fields.
type PublicSettings struct {
	HotelName                string   `json:"hotel_name"`
	Phone                    string   `json:"phone"`
	WhatsApp                 string   `json:"whatsapp"`
	Email                    string   `json:"email"`
	Address                  string   `json:"address"`
	MapURL                   string   `json:"map_url"`
	CheckInTime              string   `json:"check_in_time"`
	CheckOutTime             string   `json:"check_out_time"`
	Policies                 []string `json:"policies"`
	FooterText               string   `json:"footer_text"`
	HeroTitle                string   `json:"hero_title"`
	HeroSubtitle             string   `json:"hero_subtitle"`
	Tagline                  string   `json:"tagline"`
	LocationLabel            string   `json:"location_label"`
	FacebookURL              string   `json:"facebook_url"`
	InstagramURL             string   `json:"instagram_url"`
	Currency                 string   `json:"currency"`
	DepositPercent           int32    `json:"deposit_percent"`
	DepositEnabled           bool     `json:"deposit_enabled"`
	PhoneVerificationEnabled bool     `json:"phone_verification_enabled"`
	ShowLanguageToggle       bool     `json:"show_language_toggle"`
}

func publicSettingsFrom(s database.Setting) PublicSettings {
	policies := []string{}
	for _, line := range strings.Split(s.Policies, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			policies = append(policies, line)
		}
	}
	return PublicSettings{
		HotelName:                s.HotelName,
		Phone:                    s.Phone,
		WhatsApp:                 s.Whatsapp,
		Email:                    s.Email,
		Address:                  s.Address,
		MapURL:                   s.MapUrl,
		CheckInTime:              s.CheckInTime,
		CheckOutTime:             s.CheckOutTime,
		Policies:                 policies,
		FooterText:               s.FooterText,
		HeroTitle:                s.HeroTitle,
		HeroSubtitle:             s.HeroSubtitle,
		Tagline:                  s.Tagline,
		LocationLabel:            s.LocationLabel,
		FacebookURL:              s.FacebookUrl,
		InstagramURL:             s.InstagramUrl,
		Currency:                 s.Currency,
		DepositPercent:           s.DepositPercent,
		DepositEnabled:           s.DepositEnabled,
		PhoneVerificationEnabled: s.PhoneVerificationEnabled,
		ShowLanguageToggle:       s.ShowLanguageToggle,
	}
}

// GET /settings/public
func (h *SettingHandler) GetPublicSettings(c *gin.Context) {
	settings, err := h.DB.GetSettings(c.Request.Context())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Hotel settings not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch settings"})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, publicSettingsFrom(settings))
}

type adminSettingsResponse struct {
	database.Setting
	SmsSenderFallback bool   `json:"sms_sender_fallback"`
	SmsLastErrorAt    string `json:"sms_last_error_at,omitempty"`
}

// GET /settings (staff/admin only)
func (h *SettingHandler) GetSettings(c *gin.Context) {
	settings, err := h.DB.GetSettings(c.Request.Context())
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Hotel settings not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch settings"})
		return
	}

	resp := adminSettingsResponse{
		Setting:           settings,
		SmsSenderFallback: env("SMS_SENDER_ID") != "",
	}
	if settings.SmsLastErrorAt.Valid {
		resp.SmsLastErrorAt = settings.SmsLastErrorAt.Time.UTC().Format(time.RFC3339)
	}
	c.JSON(http.StatusOK, resp)
}

var (
	bdPhonePattern  = regexp.MustCompile(`^01\d{3}-?\d{6}$`)
	whatsappPattern = regexp.MustCompile(`^\+?[1-9]\d{7,14}$`)
	timePattern     = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

func validEmailAddress(s string) bool {
	if len(s) == 0 || len(s) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil {
		return false
	}
	return addr.Address == s && strings.Contains(s, "@")
}

func validHTTPURL(s string, max int) bool {
	if len(s) == 0 || len(s) > max {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// validateSettings trims the request and checks every field. It returns the
// first invalid field name and a message for the admin UI.
func validateSettings(req *UpdateSettingsRequest) (string, string) {
	req.HotelName = strings.TrimSpace(req.HotelName)
	req.Phone = strings.TrimSpace(req.Phone)
	req.WhatsApp = strings.TrimSpace(req.WhatsApp)
	req.Email = strings.TrimSpace(req.Email)
	req.Address = strings.TrimSpace(req.Address)
	req.MapURL = strings.TrimSpace(req.MapURL)
	req.CheckInTime = strings.TrimSpace(req.CheckInTime)
	req.CheckOutTime = strings.TrimSpace(req.CheckOutTime)
	req.Policies = strings.TrimSpace(req.Policies)
	req.FooterText = strings.TrimSpace(req.FooterText)
	req.HeroTitle = strings.TrimSpace(req.HeroTitle)
	req.HeroSubtitle = strings.TrimSpace(req.HeroSubtitle)
	req.Tagline = strings.TrimSpace(req.Tagline)
	req.LocationLabel = strings.TrimSpace(req.LocationLabel)
	req.FacebookURL = strings.TrimSpace(req.FacebookURL)
	req.InstagramURL = strings.TrimSpace(req.InstagramURL)
	req.AdminName = strings.TrimSpace(req.AdminName)
	req.AdminEmail = strings.TrimSpace(req.AdminEmail)
	req.SmsSenderID = strings.TrimSpace(req.SmsSenderID)

	if n := len(req.HotelName); n < 2 || n > 120 {
		return "hotel_name", "Hotel name must be 2 to 120 characters."
	}
	if !bdPhonePattern.MatchString(req.Phone) || len(req.Phone) > 20 {
		return "phone", "Enter a valid phone number, like 01711-000111."
	}
	if !whatsappPattern.MatchString(strings.ReplaceAll(req.WhatsApp, " ", "")) {
		return "whatsapp", "Use digits only for WhatsApp, with country code, like 8801711000111."
	}
	req.WhatsApp = strings.ReplaceAll(req.WhatsApp, " ", "")
	if !validEmailAddress(req.Email) {
		return "email", "Enter a valid hotel email address."
	}
	if n := len(req.Address); n < 4 || n > 200 {
		return "address", "Address must be 4 to 200 characters."
	}
	if req.MapURL != "" && !validHTTPURL(req.MapURL, 500) {
		return "map_url", "Map link must be a full http(s) URL."
	}
	if !timePattern.MatchString(req.CheckInTime) {
		return "check_in_time", "Check-in time must use 24-hour HH:MM, like 12:00."
	}
	if !timePattern.MatchString(req.CheckOutTime) {
		return "check_out_time", "Check-out time must use 24-hour HH:MM, like 11:00."
	}
	if n := len(req.Policies); n > 1000 {
		return "policies", "Policies must be 1000 characters or less."
	}
	if n := len(req.FooterText); n > 500 {
		return "footer_text", "Footer text must be 500 characters or less."
	}
	if n := len(req.HeroTitle); n < 2 || n > 120 {
		return "hero_title", "Hero title must be 2 to 120 characters."
	}
	if n := len(req.HeroSubtitle); n > 300 {
		return "hero_subtitle", "Hero text must be 300 characters or less."
	}
	if n := len(req.Tagline); n > 80 {
		return "tagline", "Tagline must be 80 characters or less."
	}
	if n := len(req.LocationLabel); n < 2 || n > 120 {
		return "location_label", "Short location must be 2 to 120 characters."
	}
	if req.FacebookURL != "" && !validHTTPURL(req.FacebookURL, 300) {
		return "facebook_url", "Facebook link must be a full http(s) URL."
	}
	if req.InstagramURL != "" && !validHTTPURL(req.InstagramURL, 300) {
		return "instagram_url", "Instagram link must be a full http(s) URL."
	}
	if n := len(req.AdminName); n < 2 || n > 120 {
		return "admin_name", "Your name must be 2 to 120 characters."
	}
	if !validEmailAddress(req.AdminEmail) {
		return "admin_email", "Enter a valid admin email address."
	}
	if req.DepositPercent < 0 || req.DepositPercent > 100 {
		return "deposit_percent", "Deposit percent must be between 0 and 100."
	}
	if len(req.SmsSenderID) > 32 {
		return "sms_sender_id", "Sender ID must be 32 characters or less."
	}
	for _, r := range req.SmsSenderID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ' ' || r == '.' || r == '_' || r == '-') {
			return "sms_sender_id", "Sender ID can use letters, numbers, spaces, dots, dashes and underscores."
		}
	}
	return "", ""
}

// PUT /settings (staff/admin only)
func (h *SettingHandler) UpdateSettings(c *gin.Context) {
	var req UpdateSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check the settings and try again."})
		return
	}
	if field, msg := validateSettings(&req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg, "field": field})
		return
	}

	ctx := c.Request.Context()
	current, err := h.DB.GetSettings(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load settings"})
		return
	}
	depositEnabled := current.DepositEnabled
	if req.DepositEnabled != nil {
		depositEnabled = *req.DepositEnabled
	}
	phoneVerificationEnabled := current.PhoneVerificationEnabled
	if req.PhoneVerificationEnabled != nil {
		phoneVerificationEnabled = *req.PhoneVerificationEnabled
	}
	showLanguageToggle := current.ShowLanguageToggle
	if req.ShowLanguageToggle != nil {
		showLanguageToggle = *req.ShowLanguageToggle
	}
	if phoneVerificationEnabled && !smsSenderAvailable(req.SmsSenderID) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Add an SMS sender ID before turning on phone verification.",
			"field": "sms_sender_id",
		})
		return
	}
	// A new sender ID makes an old delivery warning stale.
	if req.SmsSenderID != current.SmsSenderID {
		_ = h.DB.ClearSmsDeliveryError(ctx)
	}

	updated, err := h.DB.UpdateSettings(ctx, database.UpdateSettingsParams{
		HotelName:                req.HotelName,
		Phone:                    req.Phone,
		Whatsapp:                 req.WhatsApp,
		Email:                    req.Email,
		Address:                  req.Address,
		MapUrl:                   req.MapURL,
		CheckInTime:              req.CheckInTime,
		CheckOutTime:             req.CheckOutTime,
		Policies:                 req.Policies,
		FooterText:               req.FooterText,
		HeroTitle:                req.HeroTitle,
		HeroSubtitle:             req.HeroSubtitle,
		Tagline:                  req.Tagline,
		LocationLabel:            req.LocationLabel,
		FacebookUrl:              req.FacebookURL,
		InstagramUrl:             req.InstagramURL,
		AdminName:                req.AdminName,
		AdminEmail:               req.AdminEmail,
		DepositPercent:           req.DepositPercent,
		DepositEnabled:           depositEnabled,
		PhoneVerificationEnabled: phoneVerificationEnabled,
		ShowLanguageToggle:       showLanguageToggle,
		SmsSenderID:              req.SmsSenderID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Settings row (id=1) not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update settings"})
		return
	}

	logAudit(c, h.DB, "settings.update", "settings", "1", "Updated hotel settings", nil)
	c.JSON(http.StatusOK, updated)
}
