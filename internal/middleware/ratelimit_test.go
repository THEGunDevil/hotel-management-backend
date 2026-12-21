package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func TestUnavailableRedisEnvironmentPolicy(t *testing.T) {
	t.Setenv("REDIS_URL", "redis://127.0.0.1:1")
	t.Setenv("RATE_LIMIT_PROXY_SECRET", strings.Repeat("s", 32))
	t.Setenv("APP_ENV", "development")
	limits, err := NewRateLimits()
	if err != nil {
		t.Fatal(err)
	}
	defer limits.Close()
	if _, ok := limits.store.(*memoryStore); !ok {
		t.Fatal("development should fall back to local counters")
	}
	t.Setenv("APP_ENV", "production")
	if _, err := NewRateLimits(); err == nil {
		t.Fatal("production must reject unavailable Redis")
	}
}

func TestSignedClientIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := []byte(strings.Repeat("s", 32))
	limits := &RateLimits{proxySecret: secret}
	ip := "203.0.113.4"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts + "." + ip))
	signature := hex.EncodeToString(mac.Sum(nil))
	for _, tc := range []struct{ sig, timestamp, want string }{
		{signature, ts, ip}, {"bad", ts, "192.0.2.1"},
		{signature, "1", "192.0.2.1"},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Request.RemoteAddr = "192.0.2.1:1234"
		c.Request.Header.Set("X-Rate-Limit-IP", ip)
		c.Request.Header.Set("X-Rate-Limit-Timestamp", tc.timestamp)
		c.Request.Header.Set("X-Rate-Limit-Signature", tc.sig)
		if got := limits.clientIP(c); got != tc.want {
			t.Errorf("got %s want %s", got, tc.want)
		}
	}
}

// Set REDIS_TEST_URL to run against a disposable Redis database.
func TestRedisSharedCounter(t *testing.T) {
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		t.Skip("REDIS_TEST_URL not set")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	first, second := redis.NewClient(opts), redis.NewClient(opts)
	defer first.Close()
	defer second.Close()
	ctx := context.Background()
	key := "hotel:test:rate:" + strconv.FormatInt(time.Now().UnixNano(), 10)
	defer first.Del(ctx, key)
	for i, store := range []*redisStore{{client: first}, {client: second}} {
		count, ttl, err := store.increment(ctx, key, time.Minute)
		if err != nil || count != int64(i+1) || ttl <= 0 {
			t.Fatalf("count=%d ttl=%v err=%v", count, ttl, err)
		}
	}
}

func TestSharedLimitsAndAccountNormalization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	store := &memoryStore{hits: make(map[string]memoryWindow)}
	a, b := &RateLimits{store: store}, &RateLimits{store: store}
	router := func(l *RateLimits) *gin.Engine {
		r := gin.New()
		r.POST("/login", l.RateLimiterWith(20, time.Minute), l.LoginAccountLimit(), func(c *gin.Context) { c.Status(200) })
		return r
	}
	routers := []*gin.Engine{router(a), router(b)}
	for i := 0; i < 31; i++ {
		body := `{"identifier":" Test@Example.com "}`
		req := httptest.NewRequest("POST", "/login", strings.NewReader(body))
		req.RemoteAddr = "192.0.2." + strconv.Itoa(i+1) + ":1234"
		w := httptest.NewRecorder()
		routers[i%2].ServeHTTP(w, req)
		want := http.StatusOK
		if i == 30 {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Fatalf("attempt %d: got %d want %d", i, w.Code, want)
		}
	}
	if loginIdentifier("+880 1712-345678") != loginIdentifier("01712345678") {
		t.Fatal("phone normalization differs")
	}
}
