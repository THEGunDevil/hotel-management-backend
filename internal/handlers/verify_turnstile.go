package handlers

// import (
// 	"context"
// 	"encoding/json"
// 	"errors"
// 	"fmt"
// 	"net/http"
// 	"net/url"
// 	"os"
// 	"strings"
// 	"time"
// )
// 
// const turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
// 
// var (
// 	// ErrTurnstileFailed means Cloudflare rejected the token (bad, expired or reused).
// 	ErrTurnstileFailed = errors.New("turnstile verification failed")
// 	// ErrTurnstileUnavailable means we could not get an answer from Cloudflare.
// 	ErrTurnstileUnavailable = errors.New("turnstile service unavailable")
// )
// 
// var turnstileClient = &http.Client{Timeout: 5 * time.Second}
// 
// type turnstileResponse struct {
// 	Success     bool     `json:"success"`
// 	ChallengeTS string   `json:"challenge_ts"`
// 	Hostname    string   `json:"hostname"`
// 	ErrorCodes  []string `json:"error-codes"`
// 	Action      string   `json:"action"`
// }
// 
// // VerifyTurnstile checks a token against Cloudflare's siteverify endpoint.
// // remoteIP is optional but recommended.
// func VerifyTurnstile(ctx context.Context, token, remoteIP string) error {
// 	secret := os.Getenv("TURNSTILE_SECRET_KEY")
// 	if secret == "" {
// 		return fmt.Errorf("%w: TURNSTILE_SECRET_KEY is not set", ErrTurnstileUnavailable)
// 	}
// 	if token == "" {
// 		return ErrTurnstileFailed
// 	}
// 
// 	form := url.Values{}
// 	form.Set("secret", secret)
// 	form.Set("response", token)
// 	if remoteIP != "" {
// 		form.Set("remoteip", remoteIP)
// 	}
// 
// 	req, err := http.NewRequestWithContext(
// 		ctx, http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()),
// 	)
// 	if err != nil {
// 		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
// 	}
// 	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
// 
// 	resp, err := turnstileClient.Do(req)
// 	if err != nil {
// 		return fmt.Errorf("%w: %v", ErrTurnstileUnavailable, err)
// 	}
// 	defer resp.Body.Close()
// 
// 	var result turnstileResponse
// 	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
// 		return fmt.Errorf("%w: bad response: %v", ErrTurnstileUnavailable, err)
// 	}
// 
// 	if !result.Success {
// 		return fmt.Errorf("%w: %s", ErrTurnstileFailed, strings.Join(result.ErrorCodes, ", "))
// 	}
// 
// 	// Optional: confirm the token was issued for one of your own hostnames.
// 	// Uncomment and adjust once the site is live.
// 	//
// 	// allowed := map[string]bool{
// 	// 	"typerush.dpdns.org":     true,
// 	// 	"www.typerush.dpdns.org": true,
// 	// }
// 	// if !allowed[result.Hostname] {
// 	// 	return fmt.Errorf("%w: unexpected hostname %q", ErrTurnstileFailed, result.Hostname)
// 	// }
// 
// 	return nil
// }