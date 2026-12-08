package security

import (
	"sync"
	"time"
)

// RateLimiter membatasi jumlah percobaan per kunci (mis. IP) dalam jendela waktu geser.
type RateLimiter struct {
	mu          sync.Mutex
	maxAttempts int
	window      time.Duration
	entries     map[string][]time.Time
	lastSweep   time.Time
}

// NewRateLimiter membuat limiter baru (mis. 10 percobaan per 15 menit).
func NewRateLimiter(maxAttempts int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		maxAttempts: maxAttempts,
		window:      window,
		entries:     make(map[string][]time.Time),
		lastSweep:   time.Now(),
	}
}

// Allow mencatat percobaan dan mengembalikan (true, 0) jika diizinkan,
// atau (false, retryAfter) jika batas terlampaui.
func (rl *RateLimiter) Allow(key string) (bool, time.Duration) {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Bersihkan entry usang secara berkala agar memori tetap kecil.
	if now.Sub(rl.lastSweep) > rl.window {
		for k, times := range rl.entries {
			kept := filterAfter(times, cutoff)
			if len(kept) == 0 {
				delete(rl.entries, k)
			} else {
				rl.entries[k] = kept
			}
		}
		rl.lastSweep = now
	}

	recent := filterAfter(rl.entries[key], cutoff)
	if len(recent) >= rl.maxAttempts {
		rl.entries[key] = recent
		retryAfter := recent[0].Add(rl.window).Sub(now)
		if retryAfter < time.Second {
			retryAfter = time.Second
		}
		return false, retryAfter
	}

	rl.entries[key] = append(recent, now)
	return true, 0
}

// Reset menghapus riwayat percobaan untuk key tertentu (mis. setelah login berhasil).
func (rl *RateLimiter) Reset(key string) {
	rl.mu.Lock()
	delete(rl.entries, key)
	rl.mu.Unlock()
}

func filterAfter(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	out := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}
