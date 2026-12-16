package plugin

import (
	"sync"
	"sync/atomic"
)

// EventHandler handles an event emitted on the host EventBus.
type EventHandler func(event string, payload any)

type eventSub struct {
	id      uint64
	event   string
	handler EventHandler
}

// EventBus dispatches host/plugin events with re-entrancy depth protection and
// panic isolation so subscribers cannot trigger infinite event loops or crashes.
type EventBus struct {
	mu     sync.RWMutex
	subs   []eventSub
	nextID uint64
	depth  atomic.Int32
}

const maxEventDepth = 8

// NewEventBus creates an isolated EventBus instance.
func NewEventBus() *EventBus {
	return &EventBus{}
}

// Subscribe registers handler for event and returns a Disposable handle to unsubscribe.
func (b *EventBus) Subscribe(event string, handler EventHandler) Disposable {
	if event == "" || handler == nil {
		return DisposableFunc(nil)
	}
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	b.subs = append(b.subs, eventSub{id: id, event: event, handler: handler})
	b.mu.Unlock()

	return DisposableFunc(func() {
		b.mu.Lock()
		for i, s := range b.subs {
			if s.id == id {
				b.subs = append(b.subs[:i], b.subs[i+1:]...)
				break
			}
		}
		b.mu.Unlock()
	})
}

// Emit invokes all subscribers for event (or "*" wildcard) asynchronously/safely.
// Calls beyond maxEventDepth are dropped to prevent cyclic event storms.
func (b *EventBus) Emit(event string, payload any) {
	if event == "" {
		return
	}
	if b.depth.Add(1) > maxEventDepth {
		b.depth.Add(-1)
		return
	}
	defer b.depth.Add(-1)

	b.mu.RLock()
	var matched []EventHandler
	for _, s := range b.subs {
		if s.event == event || s.event == "*" {
			matched = append(matched, s.handler)
		}
	}
	b.mu.RUnlock()

	for _, h := range matched {
		func() {
			defer func() { _ = recover() }()
			h(event, payload)
		}()
	}
}
