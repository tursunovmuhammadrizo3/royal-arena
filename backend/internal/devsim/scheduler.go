package devsim

import (
	"context"
	"sync"
	"time"
)

type botScheduler struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	stopped bool
	timers  map[uint64]*time.Timer
	nextID  uint64
	wg      sync.WaitGroup
}

func newBotScheduler(parentCtx context.Context) *botScheduler {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	return &botScheduler{
		ctx:    ctx,
		cancel: cancel,
		timers: make(map[uint64]*time.Timer),
	}
}

func (s *botScheduler) Context() context.Context {
	return s.ctx
}

func (s *botScheduler) Schedule(delay time.Duration, fn func()) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.nextID++
	id := s.nextID
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		if s.stopped {
			delete(s.timers, id)
			s.mu.Unlock()
			return
		}
		delete(s.timers, id)
		s.wg.Add(1)
		s.mu.Unlock()
		defer s.wg.Done()

		if s.ctx.Err() != nil {
			return
		}
		fn()
	})
	s.timers[id] = timer
	s.mu.Unlock()
}

func (s *botScheduler) Stop() {
	s.cancel()
	s.mu.Lock()
	s.stopped = true
	for id, t := range s.timers {
		t.Stop()
		delete(s.timers, id)
	}
	s.mu.Unlock()
	s.wg.Wait()
}
