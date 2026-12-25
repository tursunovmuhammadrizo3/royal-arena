package bots

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

const (
	defaultSupervisorBackoff = 2 * time.Second
	maxSupervisorBackoff     = 5 * time.Second
	defaultTickTimeout       = 10 * time.Second
)

func runSupervised(ctx context.Context, logger *slog.Logger, name string, backoff time.Duration, fn func(context.Context) error) {
	if logger == nil {
		logger = slog.Default()
	}
	if backoff <= 0 {
		backoff = defaultSupervisorBackoff
	}
	delay := backoff
	for {
		if ctx.Err() != nil {
			return
		}
		err := invokeSafely(ctx, logger, name, fn)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			return
		}
		logger.Error("bot_supervisor_restarting", "worker", name, "error", err, "backoff", delay.String())
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if delay < maxSupervisorBackoff {
			delay = delay * 2
			if delay > maxSupervisorBackoff {
				delay = maxSupervisorBackoff
			}
		}
	}
}

func invokeSafely(ctx context.Context, logger *slog.Logger, name string, fn func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("bot_supervisor_panic_recovered", "worker", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic in %s: %v", name, r)
		}
	}()
	return fn(ctx)
}

func safeGo(wg *sync.WaitGroup, logger *slog.Logger, name string, fn func()) {
	if logger == nil {
		logger = slog.Default()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() {
			if r := recover(); r != nil {
				logger.Error("bot_goroutine_panic_recovered", "worker", name, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			}
		}()
		fn()
	}()
}
