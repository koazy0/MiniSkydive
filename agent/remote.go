// SPDX-License-Identifier: Apache-2.0
// Per-session state for the upstream image-deduplication and context negotiation protocol.
package agent

import (
	"context"
	"crypto/rand"
	"sync"
	"time"
)

// Each session owns a separate opaque cache id. Only confirmed uploads may be
// referenced. Fast, slow and background prefill requests can overlap.
type MediaCache struct {
	ID    string
	mu    sync.Mutex
	known map[string]bool
}

func NewMediaCache() *MediaCache {
	return &MediaCache{ID: rand.Text(), known: map[string]bool{}}
}
func (c *MediaCache) Known(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.known[key]
}
func (c *MediaCache) Record(keys []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.known)+len(keys) > 4096 {
		clear(c.known)
	}
	for _, k := range keys {
		c.known[k] = true
	}
}
func (c *MediaCache) Forget(keys []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(keys) == 0 {
		clear(c.known)
		return
	}
	for _, k := range keys {
		delete(c.known, k)
	}
}

type Negotiator interface {
	ContextLimit(context.Context) int
	ImageDedup(context.Context) bool
}

// negotiate respects smaller context windows without extending the user budget.
func (s *Session) negotiate(ctx context.Context, m Model, frame Frame) {
	owner, _ := m.(cacheOwner)
	if s.mediaOwner != nil && (owner == nil || owner.CacheScope() != s.mediaOwner.CacheScope()) {
		s.releaseMedia()
		s.limitChecked = false
		s.mediaChecked = false
		s.mem.budget = s.config.InputTokens
	}
	s.mediaOwner = owner
	remote, ok := m.(Negotiator)
	if !ok {
		return
	}
	if !s.limitChecked {
		limit := remote.ContextLimit(ctx)
		if ctx.Err() != nil {
			return
		}
		if limit >= 4096 {
			s.mem.budget = min(s.mem.budget, max(2048, limit-4096))
		}
		s.limitChecked = true
	}
	if !s.mediaChecked && len(frame.JPEG) > 0 {
		enabled := remote.ImageDedup(ctx)
		if ctx.Err() != nil {
			return
		}
		if enabled {
			s.media = NewMediaCache()
		}
		s.mediaChecked = true
	}
}

type cacheOwner interface {
	CacheScope() string
	ReleaseMedia(context.Context, string)
}

// Separate an interruption (Stop, preserves the conversation) from disposal.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.Stop()
	s.serial.Lock()
	defer s.serial.Unlock()
	s.releaseMedia()
}
func (s *Session) releaseMedia() {
	s.warmJobs.Wait()
	if s.media != nil && s.mediaOwner != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s.mediaOwner.ReleaseMedia(ctx, s.media.ID)
		s.media.Forget(nil)
	}
	s.media = nil
	s.mediaOwner = nil
}
