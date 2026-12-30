// Package flight makes concurrent callers with the same key share one execution.
package flight

import (
	"context"
	"sync"
)

type call struct {
	done chan struct{}
	err  error
}

// Group deduplicates concurrent work by key. The zero value is ready to use.
type Group[K comparable] struct {
	mu       sync.Mutex
	inflight map[K]*call
}

// Do runs fn once for all concurrent callers with the same key.
// fn runs on a context that is not cancelled when the first caller gives up,
// because other callers may still be waiting for the result.
func (g *Group[K]) Do(ctx context.Context, key K, fn func(context.Context) error) error {
	g.mu.Lock()
	if g.inflight == nil {
		g.inflight = make(map[K]*call)
	}
	c, ok := g.inflight[key]
	if !ok {
		c = &call{done: make(chan struct{})}
		g.inflight[key] = c
		go func() {
			c.err = fn(context.WithoutCancel(ctx))
			g.mu.Lock()
			delete(g.inflight, key)
			g.mu.Unlock()
			close(c.done) // wakes every waiter at once
		}()
	}
	g.mu.Unlock()

	select {
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
