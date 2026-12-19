package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

type rateWindow struct {
	start time.Time
	count int
}

// RateLimiter allows a small number of requests per IP each minute.
func RateLimiter() gin.HandlerFunc {
	return RateLimiterWith(30, time.Minute)
}

// RateLimiterWith limits requests per client IP and route.
func RateLimiterWith(limit int, window time.Duration) gin.HandlerFunc {
	var mu sync.Mutex
	hits := make(map[string]*rateWindow)
	lastCleanup := time.Now()

	return func(c *gin.Context) {
		now := time.Now()
		key := c.ClientIP() + "|" + c.FullPath()

		mu.Lock()
		if now.Sub(lastCleanup) > window {
			for k, v := range hits {
				if now.Sub(v.start) >= window {
					delete(hits, k)
				}
			}
			lastCleanup = now
		}
		entry, ok := hits[key]
		if !ok || now.Sub(entry.start) >= window {
			entry = &rateWindow{start: now, count: 0}
			hits[key] = entry
		}
		entry.count++
		allowed := entry.count <= limit
		mu.Unlock()

		if !allowed {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "Too many requests. Please try again later.",
			})
			return
		}
		c.Next()
	}
}
