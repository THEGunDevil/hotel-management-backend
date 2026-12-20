package handlers

import (
	"context"
	"strings"

	"hotel-management-backend/internal/database"
)

// phoneVerificationEnabled reads the admin toggle. It defaults to false when
// the settings row cannot be loaded.
func phoneVerificationEnabled(ctx context.Context, db *database.Queries) bool {
	s, err := db.GetSettings(ctx)
	if err != nil {
		return false
	}
	return s.PhoneVerificationEnabled
}

// smsSenderID returns the sender ID saved by the admin, or an empty string.
func smsSenderID(ctx context.Context, db *database.Queries) string {
	s, err := db.GetSettings(ctx)
	if err != nil {
		return ""
	}
	return s.SmsSenderID
}

// smsSenderAvailable reports whether an admin sender ID or the SMS_SENDER_ID
// environment fallback is set.
func smsSenderAvailable(sender string) bool {
	return strings.TrimSpace(sender) != "" || env("SMS_SENDER_ID") != ""
}
