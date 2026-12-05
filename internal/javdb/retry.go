package javdb

import (
	"context"
	"errors"
	"time"
)

func (c *Client) deferRateLimit(err error) bool {
	var response *HTTPError
	if !errors.As(err, &response) || response.StatusCode != 429 {
		return false
	}
	delay := response.RetryAfter
	if delay <= 0 {
		delay = time.Second
	}
	c.deferRequests(delay)
	return true
}

const (
	maxRateLimitRetries = 3
	maxRateLimitWait    = 2 * time.Minute
)

// All API callers share the cooldown, including library and subscription workers.
// A late response must never shorten an already announced Retry-After interval.
func (c *Client) deferRequests(delay time.Duration) {
	until := time.Now().Add(delay)
	c.cooldownMu.Lock()
	if until.After(c.cooldownUntil) {
		c.cooldownUntil = until
	}
	c.cooldownMu.Unlock()
}

func (c *Client) cooldown() time.Duration {
	c.cooldownMu.Lock()
	defer c.cooldownMu.Unlock()
	return time.Until(c.cooldownUntil)
}

func (c *Client) waitCooldown(ctx context.Context, deadline time.Time) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		delay := c.cooldown()
		if delay <= 0 {
			return nil
		}
		// Long cooldowns outlive this call so callers never hit the server early.
		if delay > time.Until(deadline) {
			return &HTTPError{StatusCode: 429, RetryAfter: delay}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Client) waitRequest(ctx context.Context, deadline time.Time) error {
	for {
		if err := c.waitCooldown(ctx, deadline); err != nil {
			return err
		}
		if err := c.limiter.Wait(ctx); err != nil {
			return err
		}
		// Another in-flight request may have received 429 while this one waited
		// for its rate token. Recheck, and pace callers again after the cooldown.
		if c.cooldown() <= 0 {
			return nil
		}
	}
}
