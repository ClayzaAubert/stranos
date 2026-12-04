// Package events provides an in-process pub/sub bus for SSE.
package events

import "sync"

// Event is one bus message.
type Event struct {
	ID        int64
	Name      string
	ProjectID string
	ReleaseID string
	Data      any
}

// Sub is a subscription. Match on empty fields means "any".
type Sub struct {
	ch        chan Event
	projectID string
	releaseID string
	bus       *Bus
	once      sync.Once
}

// C returns the receive channel.
func (s *Sub) C() <-chan Event { return s.ch }

// Close unsubscribes.
func (s *Sub) Close() {
	s.once.Do(func() {
		s.bus.mu.Lock()
		delete(s.bus.subs, s)
		close(s.ch)
		s.bus.mu.Unlock()
	})
}

// Bus fans out events to subscribers.
type Bus struct {
	mu   sync.RWMutex
	subs map[*Sub]struct{}
}

// NewBus creates a bus.
func NewBus() *Bus { return &Bus{subs: map[*Sub]struct{}{}} }

// Subscribe registers a subscriber filtered by project and/or release.
func (b *Bus) Subscribe(projectID, releaseID string) *Sub {
	s := &Sub{ch: make(chan Event, 256), projectID: projectID, releaseID: releaseID, bus: b}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s
}

// Publish delivers an event without blocking slow consumers.
func (b *Bus) Publish(ev Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		if s.projectID != "" && s.projectID != ev.ProjectID {
			continue
		}
		if s.releaseID != "" && s.releaseID != ev.ReleaseID {
			continue
		}
		select {
		case s.ch <- ev:
		default:
			// Slow consumer: drop; SSE clients fall back to REST polling.
		}
	}
}

// Count returns the number of live subscriptions.
func (b *Bus) Count() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}
