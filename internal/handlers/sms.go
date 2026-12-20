package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
)

const bulkSMSBDURL = "https://bulksmsbd.net/api/smsapi"

// SMSError is a provider rejection with its BulkSMSBD response code.
type SMSError struct {
	Code    int
	Message string
}

func (e *SMSError) Error() string {
	return fmt.Sprintf("sms: error %d: %s", e.Code, e.Message)
}

// SendVerificationSMS sends the code through BulkSMSBD.
// The sender ID comes from admin settings, with SMS_SENDER_ID as a fallback.
// Env: SMS_API_KEY, SMS_SENDER_ID.
func SendVerificationSMS(ctx context.Context, phone, code, senderOverride string) error {
	apiKey := env("SMS_API_KEY")
	sender := strings.TrimSpace(senderOverride)
	if sender == "" {
		sender = env("SMS_SENDER_ID")
	}
	if apiKey == "" || sender == "" {
		if env("APP_ENV") == "development" {
			log.Printf("[DEV SMS] to=%s code=%s", phone, code)
			return nil
		}
		return errors.New("SMS_API_KEY or SMS_SENDER_ID is not set")
	}

	form := url.Values{
		"api_key":  {apiKey},
		"senderid": {sender},
		"type":     {"text"},
		"number":   {"88" + phone},
		"message":  {fmt.Sprintf("Your %s verification code is %s", hotelName(), code)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, bulkSMSBDURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := emailHTTPClient.Do(req)
	if err != nil {
		// Do not wrap err: it can contain the request URL.
		return errors.New("sms: request failed")
	}
	defer resp.Body.Close()

	var out struct {
		Code int    `json:"response_code"`
		Msg  string `json:"error_message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("sms: bad response (status %d): %w", resp.StatusCode, err)
	}
	if out.Code != 202 {
		return &SMSError{Code: out.Code, Message: out.Msg}
	}
	return nil
}
