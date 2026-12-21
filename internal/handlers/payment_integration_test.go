package handlers

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"hotel-management-backend/internal/database"
)

// Run only against an explicitly supplied disposable PostgreSQL database.
func TestConcurrentPaymentRecording(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "payment_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, `
		CREATE TABLE bookings (
			id uuid PRIMARY KEY, user_id uuid, user_name text, phone text DEFAULT '', room_id uuid,
			check_in date, check_out date, total int, extra int, extra_note text DEFAULT '',
			status text, payment_plan text DEFAULT '', deposit_method text, created_at timestamptz,
			updated_at timestamptz, booking_reference text DEFAULT '', phone_verified boolean DEFAULT false,
			checked_in_at timestamptz, checked_in_by uuid, checked_out_at timestamptz,
			checked_out_by uuid, email text, notes text DEFAULT '', source text DEFAULT 'website', created_by uuid, guests int DEFAULT 1
		);
		CREATE TABLE payments (
			id uuid PRIMARY KEY DEFAULT gen_random_uuid(), booking_id uuid REFERENCES bookings(id),
			amount int, method text, kind text, paid_date date, created_at timestamptz DEFAULT now(),
			trx_id text DEFAULT '', status text, recorded_by uuid
		);
		CREATE TABLE audit_logs (actor_id uuid, actor_name text, actor_role text,
			action text, entity_type text, entity_id text, summary text, details jsonb);
		CREATE TABLE activities (message text);
		CREATE TABLE otp_verifications (booking_id uuid, verification_type text);
		INSERT INTO bookings (id, user_name, total, extra, status)
		VALUES ('11111111-1111-1111-1111-111111111111', 'Test guest', 1000, 0, 'Confirmed');
	`)
	if err != nil {
		t.Fatal(err)
	}
	h := NewPaymentHandler(database.New(pool), pool)
	gin.SetMode(gin.TestMode)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Params = gin.Params{{Key: "id", Value: "11111111-1111-1111-1111-111111111111"}}
			c.Request = httptest.NewRequest("POST", "/", strings.NewReader(`{"amount":700,"method":"Cash"}`)).WithContext(ctx)
			h.AddPayment(c)
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)
	counts := map[int]int{}
	for code := range codes {
		counts[code]++
	}
	if counts[201] != 1 || counts[400] != 1 {
		t.Fatal(fmt.Sprintf("unexpected responses: %v", counts))
	}
	var total int
	if err := pool.QueryRow(ctx, "SELECT COALESCE(SUM(amount), 0) FROM payments").Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 700 {
		t.Fatalf("recorded %d, want 700", total)
	}
	// Pending payments reserve balance and can be verified without counting twice.
	var paymentID string
	if err := pool.QueryRow(ctx, `INSERT INTO payments (booking_id, amount, method, kind, status)
		VALUES ('11111111-1111-1111-1111-111111111111', 300, 'Cash', 'Balance', 'Pending')
		RETURNING id::text`).Scan(&paymentID); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: paymentID}}
	c.Request = httptest.NewRequest("POST", "/", nil).WithContext(ctx)
	h.VerifyPayment(c)
	if w.Code != 200 {
		t.Fatalf("verify pending payment: status %d", w.Code)
	}

	// A failed SMS releases only the unverified guest hold.
	_, err = pool.Exec(ctx, `
		INSERT INTO bookings (id, user_name, total, extra, status, phone_verified)
		VALUES ('22222222-2222-2222-2222-222222222222', 'Guest', 1000, 0, 'Pending', false);
		INSERT INTO otp_verifications VALUES ('22222222-2222-2222-2222-222222222222', 'booking_phone');
	`)
	if err != nil {
		t.Fatal(err)
	}
	var guestID uuid.UUID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	var id pgtype.UUID
	id.Bytes, id.Valid = guestID, true
	bh := NewBookingHandler(database.New(pool), pool)
	bh.releaseUnverifiedHold(id)
	var status string
	if err := pool.QueryRow(ctx, "SELECT status FROM bookings WHERE id=$1", id).Scan(&status); err != nil || status != "Cancelled" {
		t.Fatalf("hold status=%s err=%v", status, err)
	}
	var otpCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM otp_verifications WHERE booking_id=$1", id).Scan(&otpCount); err != nil || otpCount != 0 {
		t.Fatalf("remaining OTPs=%d err=%v", otpCount, err)
	}
}
