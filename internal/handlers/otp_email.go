package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const mailerSendAPIURL = "https://api.mailersend.com/v1/email"

var emailHTTPClient = &http.Client{Timeout: 10 * time.Second}

type otpEmailData struct {
	Code      string
	Digits    []string
	ExpiresIn int
	HotelName string
}

var otpHTML = template.Must(template.New("otp").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta name="color-scheme" content="dark">
  <meta name="supported-color-schemes" content="dark">
  <title>Verify your email</title>
</head>
<body style="margin:0;padding:0;background-color:#1f2937;">
  <div style="display:none;max-height:0;overflow:hidden;opacity:0;color:#1f2937;">
    Your {{.HotelName}} verification code is {{.Code}}. It expires in {{.ExpiresIn}} minutes.
  </div>

  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:#1f2937;">
    <tr>
      <td align="center" style="padding:40px 16px;">

        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:520px;background-color:#111827;border:1px solid #374151;border-radius:8px;">
          <tr>
            <td style="height:3px;line-height:3px;font-size:0;background-color:#d97706;border-radius:8px 8px 0 0;">&nbsp;</td>
          </tr>

          <tr>
            <td style="padding:36px 32px 8px 32px;font-family:'JetBrains Mono','SFMono-Regular',Consolas,'Courier New',monospace;">
              <p style="margin:0;font-size:12px;font-weight:700;letter-spacing:4px;text-transform:uppercase;color:#d97706;">
                {{.HotelName}}
              </p>
              <h1 style="margin:20px 0 0 0;font-size:26px;line-height:1.3;font-weight:700;color:#f3f4f6;">
                Verify your email
              </h1>
              <p style="margin:14px 0 0 0;font-size:14px;line-height:1.7;color:#9ca3af;">
                Enter this code to verify your account before booking a room.
              </p>
            </td>
          </tr>

          <tr>
            <td align="center" style="padding:28px 32px 8px 32px;">
              <table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin:0 auto;">
                <tr>
                  {{range $i, $d := .Digits}}
                  {{if $i}}<td style="width:8px;font-size:0;line-height:0;">&nbsp;</td>{{end}}
                  <td align="center" width="46" style="width:46px;height:58px;background-color:#1f2937;border:1px solid #4b5563;border-radius:6px;font-family:'JetBrains Mono','SFMono-Regular',Consolas,'Courier New',monospace;font-size:28px;font-weight:700;color:#f59e0b;">
                    {{$d}}
                  </td>
                  {{end}}
                </tr>
              </table>
            </td>
          </tr>

          <tr>
            <td style="padding:20px 32px 0 32px;font-family:'JetBrains Mono','SFMono-Regular',Consolas,'Courier New',monospace;" align="center">
              <p style="margin:0;font-size:13px;line-height:1.7;color:#9ca3af;">
                This code expires in <strong style="color:#f59e0b;">{{.ExpiresIn}} minutes</strong>.
              </p>
            </td>
          </tr>

          <tr>
            <td style="padding:28px 32px 36px 32px;font-family:'JetBrains Mono','SFMono-Regular',Consolas,'Courier New',monospace;">
              <div style="border-top:1px solid #374151;padding-top:20px;">
                <p style="margin:0;font-size:12px;line-height:1.7;color:#6b7280;">
                  Didn&rsquo;t sign up for {{.HotelName}}? You can safely ignore this email.
                  Never share this code with anyone &mdash; we will never ask for it.
                </p>
              </div>
            </td>
          </tr>
        </table>

        <p style="margin:20px 0 0 0;font-family:'JetBrains Mono','SFMono-Regular',Consolas,'Courier New',monospace;font-size:11px;color:#6b7280;">
          &copy; {{.HotelName}}
        </p>

      </td>
    </tr>
  </table>
</body>
</html>`))

func renderOTPHTML(data otpEmailData) (string, error) {
	var buf bytes.Buffer
	if err := otpHTML.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func otpText(data otpEmailData) string {
	return fmt.Sprintf(
		"%s - verify your email\n\n"+
			"Your verification code is: %s\n\n"+
			"It expires in %d minutes.\n\n"+
			"Didn't sign up for %s? You can safely ignore this email.\n"+
			"Never share this code with anyone.\n",
		data.HotelName, data.Code, data.ExpiresIn, data.HotelName,
	)
}

func splitDigits(code string) []string {
	digits := make([]string, 0, len(code))
	for _, r := range code {
		digits = append(digits, string(r))
	}
	return digits
}

func env(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}

// hotelName is the single product name used in emails, SMS and API text.
func hotelName() string {
	if name := env("HOTEL_NAME"); name != "" {
		return name
	}
	return "Hotel"
}

// phoneVerificationSMS reports whether phone verification uses SMS.
// Default is off (paused until an SMS provider is paid for).
func phoneVerificationSMS() bool {
	return strings.EqualFold(env("PHONE_VERIFICATION"), "sms")
}

// SendVerificationEmail emails the 6-digit code through MailerSend.
//
// Env vars:
//
//	MAILERSEND_API_KEY       your MailerSend API token (required)
//	MAILERSEND_SENDER_EMAIL  an address on a verified domain (required)
//	MAILERSEND_SENDER_NAME   defaults to HOTEL_NAME
func SendVerificationEmail(ctx context.Context, to, code string, expiresInMinutes int) error {
	name := hotelName()
	data := otpEmailData{
		Code:      code,
		Digits:    splitDigits(code),
		ExpiresIn: expiresInMinutes,
		HotelName: name,
	}

	// Local development without MailerSend keys: print the code instead.
	if env("APP_ENV") == "development" && env("MAILERSEND_API_KEY") == "" {
		log.Printf("[DEV EMAIL] to=%s code=%s", to, code)
		return nil
	}

	html, err := renderOTPHTML(data)
	if err != nil {
		return fmt.Errorf("render email: %w", err)
	}

	err = sendViaMailerSend(
		ctx,
		strings.TrimSpace(to),
		fmt.Sprintf("%s is your %s verification code", code, name),
		html,
		otpText(data),
	)
	// Local development: MailerSend sandbox limits or missing keys must not
	// block sign-up. Print the code in the server log instead.
	if err != nil && env("APP_ENV") == "development" {
		log.Printf("[DEV EMAIL] MailerSend failed (%v); using dev delivery", err)
		log.Printf("[DEV EMAIL] to=%s code=%s", to, code)
		return nil
	}
	return err
}

func sendViaMailerSend(ctx context.Context, to, subject, html, text string) error {
	apiKey := env("MAILERSEND_API_KEY")
	senderEmail := env("MAILERSEND_SENDER_EMAIL")
	senderName := env("MAILERSEND_SENDER_NAME")
	if apiKey == "" || senderEmail == "" {
		return errors.New("MAILERSEND_API_KEY or MAILERSEND_SENDER_EMAIL is not set")
	}
	if senderName == "" {
		senderName = hotelName()
	}

	payload := map[string]any{
		"from":    map[string]string{"email": senderEmail, "name": senderName},
		"to":      []map[string]string{{"email": to}},
		"subject": subject,
		"html":    html,
		"text":    text,
	}

	return postMailerSend(ctx, apiKey, payload)
}

// postMailerSend sends the request and treats any non-2xx status as an error
// (MailerSend answers 202 Accepted on success).
func postMailerSend(ctx context.Context, apiKey string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("mailersend: marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mailerSendAPIURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("mailersend: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := emailHTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("mailersend: send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("mailersend: api error (status %d): %s", resp.StatusCode, string(msg))
	}
	return nil
}
