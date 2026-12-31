package webhook

import (
	"context"
	"time"
)

// Dispatch calls send once. The caller supplies wait so tests need no clock.
func Dispatch(ctx context.Context, send func() error, wait func(context.Context, time.Duration) error) error {
	return send()
}
