package handlers

import (
	"context"
	"errors"
	"fmt"
	"log"

	"hotel-management-backend/internal/database"
)

// smsFailureText turns a delivery error into a short message for the admin UI.
func smsFailureText(err error) string {
	if err == nil {
		return ""
	}
	var providerErr *SMSError
	if errors.As(err, &providerErr) {
		return fmt.Sprintf(
			"BulkSMSBD rejected the SMS request (error %d): %s",
			providerErr.Code,
			providerErr.Message,
		)
	}
	return err.Error()
}

// recordSMSError saves the last failed SMS delivery so admin settings can show
// a clear warning.
func recordSMSError(ctx context.Context, db *database.Queries, err error) {
	if db == nil || err == nil {
		return
	}
	if saveErr := db.SetSmsDeliveryError(ctx, smsFailureText(err)); saveErr != nil {
		log.Printf("[SMS] save delivery error: %v", saveErr)
	}
}

// clearSMSError removes the warning after a successful SMS delivery.
func clearSMSError(ctx context.Context, db *database.Queries) {
	if db == nil {
		return
	}
	if err := db.ClearSmsDeliveryError(ctx); err != nil {
		log.Printf("[SMS] clear delivery error: %v", err)
	}
}
