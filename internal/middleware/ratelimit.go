package middleware

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type counterStore interface {
	increment(context.Context, string, time.Duration) (int64, time.Duration, error)
}

type memoryWindow struct {
	count   int64
	expires time.Time
}
type memoryStore struct {
	mu          sync.Mutex
	hits        map[string]memoryWindow
	nextCleanup time.Time
}

func (s *memoryStore) increment(_ context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.After(s.nextCleanup) {
		for k, v := range s.hits {
			if !now.Before(v.expires) {
				delete(s.hits, k)
			}
		}
		s.nextCleanup = now.Add(time.Minute)
	}
	v := s.hits[key]
	if !now.Before(v.expires) {
		v = memoryWindow{expires: now.Add(window)}
	}
	v.count++
	s.hits[key] = v
	return v.count, v.expires.Sub(now), nil
}

type redisStore struct{ client *redis.Client }

var incrementScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return {n, redis.call('PTTL', KEYS[1])}
`)

func (s *redisStore) increment(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	v, err := incrementScript.Run(ctx, s.client, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	if len(v) != 2 || v[1] < 0 {
		return 0, 0, errors.New("invalid rate limit counter")
	}
	return v[0], time.Duration(v[1]) * time.Millisecond, nil
}

type RateLimits struct {
	store       counterStore
	client      *redis.Client
	proxySecret []byte
}

// NewRateLimits requires Redis and a proxy signing key in production.
func NewRateLimits() (*RateLimits, error) {
	production := os.Getenv("APP_ENV") == "production"
	secret := os.Getenv("RATE_LIMIT_PROXY_SECRET")
	if (production || secret != "") && len(secret) < 32 {
		return nil, errors.New("RATE_LIMIT_PROXY_SECRET must contain at least 32 bytes")
	}
	l := &RateLimits{proxySecret: []byte(secret)}
	url := os.Getenv("REDIS_URL")
	if url == "" {
		if production {
			return nil, errors.New("REDIS_URL is required in production")
		}
		l.store = &memoryStore{hits: make(map[string]memoryWindow)}
		log.Print("Rate limiting uses local memory for development")
		return l, nil
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, errors.New("invalid REDIS_URL")
	}
	opts.DialTimeout = 3 * time.Second
	opts.ReadTimeout = 2 * time.Second
	opts.WriteTimeout = 2 * time.Second
	l.client = redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := l.client.Ping(ctx).Err(); err != nil {
		_ = l.client.Close()
		if !production {
			l.client = nil
			l.store = &memoryStore{hits: make(map[string]memoryWindow)}
			log.Print("Redis unavailable in development; rate limiting uses local memory. Set REDIS_URL to a reachable Redis instance to test shared limits.")
			return l, nil
		}
		return nil, errors.New("cannot connect to Redis")
	}
	l.store = &redisStore{client: l.client}
	return l, nil
}
func (l *RateLimits) Close() {
	if l.client != nil {
		_ = l.client.Close()
	}
}

// Only accept a visitor address forwarded by the application with a valid
// signature. Direct requests fall back to Gin's explicitly trusted proxies.
func (l *RateLimits) clientIP(c *gin.Context) string {
	ip := c.GetHeader("X-Rate-Limit-IP")
	ts := c.GetHeader("X-Rate-Limit-Timestamp")
	sig := c.GetHeader("X-Rate-Limit-Signature")
	if len(l.proxySecret) >= 32 && net.ParseIP(ip) != nil {
		seconds, err := strconv.ParseInt(ts, 10, 64)
		now := time.Now().Unix()
		if err == nil && seconds >= now-60 && seconds <= now+60 {
			mac := hmac.New(sha256.New, l.proxySecret)
			_, _ = mac.Write([]byte(ts + "." + ip))
			provided, err := hex.DecodeString(sig)
			if err == nil && hmac.Equal(mac.Sum(nil), provided) {
				return net.ParseIP(ip).String()
			}
		}
	}
	return c.ClientIP()
}
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
func loginIdentifier(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "@") {
		return s
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	return strings.TrimPrefix(digits, "88")
}
func (l *RateLimits) allow(c *gin.Context, key string, limit int, window time.Duration) bool {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	count, ttl, err := l.store.increment(ctx, "hotel:rate:v1:"+digest(key), window)
	if err != nil {
		log.Print("Rate limit store unavailable")
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Please try again shortly."})
		return false
	}
	if count > int64(limit) {
		seconds := int64((ttl + time.Second - 1) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", strconv.FormatInt(seconds, 10))
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "Too many requests. Please try again later."})
		return false
	}
	return true
}
func (l *RateLimits) RateLimiterWith(limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if l.allow(c, "ip|"+l.clientIP(c)+"|"+c.FullPath(), limit, window) {
			c.Next()
		}
	}
}

// LoginAccountLimit also limits attempts across IPs for the same identifier.
func (l *RateLimits) LoginAccountLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 8193))
		if err != nil || len(body) > 8192 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Invalid login request."})
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		var input struct {
			Identifier string `json:"identifier"`
		}
		if json.Unmarshal(body, &input) == nil {
			id := loginIdentifier(input.Identifier)
			if id != "" && !l.allow(c, fmt.Sprintf("account|login|%s", id), 30, 15*time.Minute) {
				return
			}
		}
		c.Next()
	}
}
