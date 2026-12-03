package apiresp

import (
	"errors"
	"time"
)

// rateLimitedError wraps ErrRateLimited and carries the retry hint supplied
// to RateLimited. Its Unwrap method makes errors.Is(err, ErrRateLimited)
// succeed; WriteError recovers the hint through errors.As.
type rateLimitedError struct {
	retryAfter time.Duration
}

// Error implements the error interface. It returns the underlying
// sentinel's text; the client-facing message is decided separately by
// publicMessage in WriteError.
func (e *rateLimitedError) Error() string {
	return ErrRateLimited.Error()
}

// Unwrap makes errors.Is(err, ErrRateLimited) succeed for values built by
// RateLimited.
func (e *rateLimitedError) Unwrap() error {
	return ErrRateLimited
}

// RateLimited builds an error that satisfies errors.Is(err, ErrRateLimited)
// and carries a retry hint. WriteError maps it to 429 rate_limited and, when
// retryAfter is positive, sets Retry-After to the hint in whole seconds
// rounded up (minimum 1). A zero or negative retryAfter yields no header.
func RateLimited(retryAfter time.Duration) error {
	return &rateLimitedError{retryAfter: retryAfter}
}

// retryAfterHint recovers the hint carried by a rateLimitedError anywhere in
// err's chain, or zero when none is present.
func retryAfterHint(err error) time.Duration {
	var rl *rateLimitedError
	if errors.As(err, &rl) && rl != nil {
		return rl.retryAfter
	}
	return 0
}

// retryAfterSeconds converts a positive duration to whole seconds, rounded
// up, with a minimum of 1.
func retryAfterSeconds(d time.Duration) int64 {
	secs := int64(d / time.Second)
	if d%time.Second != 0 {
		secs++
	}
	if secs < 1 {
		return 1
	}
	return secs
}
