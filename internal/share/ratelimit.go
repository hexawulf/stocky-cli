package share

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	// CreatePerHourPerIP is the per-client-IP upload limit.
	CreatePerHourPerIP = 10.0
	// CreateBurstPerIP is the per-client-IP upload burst size.
	CreateBurstPerIP = 3.0
	// DeletePerHourPerIP is the per-client-IP delete limit.
	DeletePerHourPerIP = 60.0
	// DeleteBurstPerIP is the per-client-IP delete burst size.
	DeleteBurstPerIP = 10.0
	// CreatePerHourGlobal is the server-wide upload limit.
	CreatePerHourGlobal = 500.0
	// CreateBurstGlobal is the server-wide upload burst size.
	CreateBurstGlobal = 30.0
	// idleEvictAge evicts per-IP buckets that have been inactive for 2 hours.
	idleEvictAge = 2 * time.Hour
)

type tokenBucket struct {
	tokens   float64
	capacity float64
	rate     float64 // tokens per second
	last     time.Time
}

func newBucket(perHour, burst float64, now time.Time) *tokenBucket {
	return &tokenBucket{
		tokens:   burst,
		capacity: burst,
		rate:     perHour / 3600.0,
		last:     now,
	}
}

func (b *tokenBucket) take(now time.Time) (bool, time.Duration) {
	if now.After(b.last) {
		elapsed := now.Sub(b.last).Seconds()
		b.tokens = math.Min(b.capacity, b.tokens+elapsed*b.rate)
		b.last = now
	}
	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}
	need := 1.0 - b.tokens
	wait := time.Duration(math.Ceil(need/b.rate)) * time.Second
	if wait < time.Second {
		wait = time.Second
	}
	return false, wait
}

// Limiter enforces in-memory per-IP and global token-bucket rate limits.
// IP keys live in memory only and are evicted after inactivity.
type Limiter struct {
	mu           sync.Mutex
	nowFn        func() time.Time
	createIP     map[string]*tokenBucket
	deleteIP     map[string]*tokenBucket
	createGlobal *tokenBucket
	lastCleanup  time.Time
}

// NewLimiter creates a Limiter using the production limits.
func NewLimiter() *Limiter {
	return NewLimiterWithClock(time.Now)
}

// NewLimiterWithClock creates a Limiter with an injectable clock for tests.
func NewLimiterWithClock(nowFn func() time.Time) *Limiter {
	now := nowFn()
	return &Limiter{
		nowFn:        nowFn,
		createIP:     make(map[string]*tokenBucket),
		deleteIP:     make(map[string]*tokenBucket),
		createGlobal: newBucket(CreatePerHourGlobal, CreateBurstGlobal, now),
		lastCleanup:  now,
	}
}

// AllowCreate checks both per-IP (10/h, burst 3) and global (500/h) create buckets.
func (l *Limiter) AllowCreate(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFn()
	l.maybeCleanupLocked(now)

	b, ok := l.createIP[ip]
	if !ok {
		b = newBucket(CreatePerHourPerIP, CreateBurstPerIP, now)
		l.createIP[ip] = b
	}
	// Check per-IP first so a blocked IP doesn't consume global tokens.
	if okIP, waitIP := b.take(now); !okIP {
		return false, waitIP
	}
	if okG, waitG := l.createGlobal.take(now); !okG {
		// Refund IP token since global limit rejected the request.
		b.tokens = math.Min(b.capacity, b.tokens+1.0)
		return false, waitG
	}
	return true, 0
}

// AllowDelete checks the per-IP delete bucket (60/h).
func (l *Limiter) AllowDelete(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFn()
	l.maybeCleanupLocked(now)

	b, ok := l.deleteIP[ip]
	if !ok {
		b = newBucket(DeletePerHourPerIP, DeleteBurstPerIP, now)
		l.deleteIP[ip] = b
	}
	return b.take(now)
}

// Cleanup evicts idle IP buckets immediately and returns the count evicted.
func (l *Limiter) Cleanup() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cleanupLocked(l.nowFn())
}

func (l *Limiter) maybeCleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < 10*time.Minute && len(l.createIP)+len(l.deleteIP) < 2048 {
		return
	}
	l.cleanupLocked(now)
}

func (l *Limiter) cleanupLocked(now time.Time) int {
	evicted := 0
	for k, b := range l.createIP {
		if now.Sub(b.last) >= idleEvictAge {
			delete(l.createIP, k)
			evicted++
		}
	}
	for k, b := range l.deleteIP {
		if now.Sub(b.last) >= idleEvictAge {
			delete(l.deleteIP, k)
			evicted++
		}
	}
	l.lastCleanup = now
	return evicted
}

// ClientIP returns the client IP for rate limiting. X-Real-IP is trusted ONLY
// when the TCP peer matches trustProxy (or is loopback when trustProxy is
// loopback). Otherwise the TCP peer IP is returned.
func ClientIP(r *http.Request, trustProxy string) string {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	peer, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return host
	}
	peer = peer.Unmap()

	if isTrustedPeer(peer, trustProxy) {
		if hdr := strings.TrimSpace(r.Header.Get("X-Real-IP")); hdr != "" {
			if realIP, err := netip.ParseAddr(hdr); err == nil {
				return realIP.Unmap().String()
			}
		}
	}
	return peer.String()
}

func isTrustedPeer(peer netip.Addr, trustProxy string) bool {
	tp := strings.TrimSpace(trustProxy)
	if tp == "" {
		return false
	}
	if tp == "127.0.0.1" || tp == "::1" || strings.EqualFold(tp, "localhost") {
		return peer.IsLoopback()
	}
	if want, err := netip.ParseAddr(tp); err == nil {
		return peer == want.Unmap()
	}
	if pfx, err := netip.ParsePrefix(tp); err == nil {
		return pfx.Contains(peer)
	}
	return false
}
