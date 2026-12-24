// Package renderdiag forwards optional renderer events to the embedding app.
package renderdiag

import "sync/atomic"

var sink atomic.Pointer[func(string, ...any)]

func Set(f func(string, ...any)) {
	if f == nil {
		sink.Store(nil)
		return
	}
	sink.Store(&f)
}

func Enabled() bool { return sink.Load() != nil }

func Note(format string, args ...any) {
	if f := sink.Load(); f != nil {
		(*f)(format, args...)
	}
}
