package utils

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"

	"github.com/gorilla/mux"
	"golang.org/x/time/rate"
)

func RateLimiterFromEnv() (*rate.Limiter, error) {
	limit, err := strconv.ParseFloat(envOr("RATE_LIMIT", "1000"), 64)
	if err != nil || limit <= 0 || math.IsNaN(limit) || math.IsInf(limit, 0) {
		return nil, fmt.Errorf("RATE_LIMIT must be a positive finite number")
	}
	burst, err := strconv.Atoi(envOr("RATE_BURST", "100"))
	if err != nil || burst <= 0 {
		return nil, fmt.Errorf("RATE_BURST must be a positive integer")
	}
	return rate.NewLimiter(rate.Limit(limit), burst), nil
}

func LimitRequests(limiter *rate.Limiter) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !limiter.Allow() {
				w.Header().Set("Retry-After", "1")
				http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
