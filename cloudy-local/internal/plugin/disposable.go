package plugin

import "sync"

// Disposable represents any host resource (source registration, timer, event subscription)
// bound to a plugin's active lifetime.
type Disposable interface {
	Dispose()
}

// DisposableFunc adapts a plain cleanup closure to Disposable.
type DisposableFunc func()

// Dispose invokes the underlying cleanup function safely.
func (fn DisposableFunc) Dispose() {
	if fn != nil {
		fn()
	}
}

// DisposableBag tracks Disposables added during a plugin lifecycle and disposes them
// cleanly in reverse (LIFO) order upon disable/unload.
type DisposableBag struct {
	mu       sync.Mutex
	disposed bool
	items    []Disposable
}

// Add registers d in the bag; if the bag was already disposed, d is disposed immediately.
func (b *DisposableBag) Add(d Disposable) {
	if d == nil {
		return
	}
	b.mu.Lock()
	if b.disposed {
		b.mu.Unlock()
		safeDispose(d)
		return
	}
	b.items = append(b.items, d)
	b.mu.Unlock()
}

// DisposeAll releases all held Disposables in LIFO order and marks the bag disposed.
func (b *DisposableBag) DisposeAll() {
	b.mu.Lock()
	if b.disposed {
		b.mu.Unlock()
		return
	}
	b.disposed = true
	items := b.items
	b.items = nil
	b.mu.Unlock()

	for i := len(items) - 1; i >= 0; i-- {
		safeDispose(items[i])
	}
}

// Reset re-arms a previously disposed bag for reuse (e.g. re-enabling a loaded plugin).
func (b *DisposableBag) Reset() {
	b.mu.Lock()
	b.disposed = false
	b.items = nil
	b.mu.Unlock()
}

// Len returns the number of currently tracked Disposables.
func (b *DisposableBag) Len() int {
	b.mu.Lock()
	n := len(b.items)
	b.mu.Unlock()
	return n
}

func safeDispose(d Disposable) {
	if d == nil {
		return
	}
	defer func() { _ = recover() }()
	d.Dispose()
}
