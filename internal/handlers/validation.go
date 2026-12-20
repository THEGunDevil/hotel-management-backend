package handlers

import (
	"fmt"
	"strings"
	"time"
)

// IsPastDate reports whether checkIn falls before today.
func IsPastDate(checkIn, today time.Time) bool {
	return checkIn.Before(today)
}

// NightsBetween returns the number of nights between checkIn and checkOut.
func NightsBetween(checkIn, checkOut time.Time) int {
	return int(checkOut.Sub(checkIn).Hours() / 24)
}

// StayTooLong reports whether nights exceeds the configured maximum.
func StayTooLong(nights, maxNights int) bool {
	return nights > maxNights
}

// GuestsOverCapacity reports whether guests exceeds room capacity.
func GuestsOverCapacity(guests, capacity int) bool {
	return guests > capacity
}

// ValidateDepositMethod checks deposit-method rules for a booking request.
func ValidateDepositMethod(paymentPlan string, depositMethod *string) error {
	if paymentPlan == "Advance deposit" && (depositMethod == nil || strings.TrimSpace(*depositMethod) == "") {
		return fmt.Errorf("depositMethod is required when paymentPlan is Advance deposit")
	}
	if depositMethod != nil && strings.TrimSpace(*depositMethod) != "" {
		method := strings.TrimSpace(*depositMethod)
		if !allowedDepositMethods[method] {
			return fmt.Errorf("depositMethod must be Cash, Card, bKash, Nagad or Bank")
		}
	}
	return nil
}
