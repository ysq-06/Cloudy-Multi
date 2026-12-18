package recognition

import (
	"context"
	"errors"
	"testing"
	"time"

	"netease-music-mygo/internal/music"
)

// listenTo has Recognize hear seconds of sound after quiet seconds of
// silence, at once, and ask answer.
func listenTo(t *testing.T, quiet, seconds int, answer func(heard time.Duration) ([]music.Recognized, error)) Matcher {
	t.Helper()
	const rate = 100
	oldCapture, oldStalled, oldNone := capture, stalledAfter, noAudioAfter
	t.Cleanup(func() { capture, stalledAfter, noAudioAfter = oldCapture, oldStalled, oldNone })
	stalledAfter, noAudioAfter = 300*time.Millisecond, 300*time.Millisecond
	capture = func(ctx context.Context, _ Source, sink func([]float32, int)) error {
		sink(make([]float32, quiet*rate), rate)
		for range seconds {
			block := make([]float32, rate)
			for i := range block {
				block[i] = 0.5
			}
			sink(block, rate)
			time.Sleep(20 * time.Millisecond)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	return func(_ context.Context, pcm []float32, rate int) ([]music.Recognized, error) {
		return answer(time.Duration(len(pcm)) * time.Second / time.Duration(rate))
	}
}

// What is not known after six seconds is listened to for longer, and asked
// about again with all that was heard, the silence before it left out.
func TestListensOnUntilKnown(t *testing.T) {
	var asked []time.Duration
	match := listenTo(t, 4, 30, func(heard time.Duration) ([]music.Recognized, error) {
		asked = append(asked, heard)
		if heard < 12*time.Second {
			return nil, nil
		}
		return []music.Recognized{{Track: music.Track{Source: "netease", ID: "19", Name: "Nineteen"}}}, nil
	})
	before := time.Now()
	results, err := Recognize(context.Background(), System, match, nil)
	if err != nil || len(results) != 1 || results[0].HeardAt.Before(before.Add(-31*time.Second)) || results[0].HeardAt.IsZero() {
		t.Fatalf("results=%+v, err=%v", results, err)
	}
	for _, d := range asked {
		if d != 6*time.Second && d != 9*time.Second && d != 12*time.Second && d != 15*time.Second {
			t.Fatalf("asked about %v", asked)
		}
	}
	if last := asked[len(asked)-1]; last < 12*time.Second {
		t.Fatalf("asked about %v, and stopped there", asked)
	}
}

// A source that ends early is asked about as it is, not waited for, and a
// silent one is told apart from a song not known.
func TestListensToSourcesThatEnd(t *testing.T) {
	var asked time.Duration
	match := listenTo(t, 0, 4, func(heard time.Duration) ([]music.Recognized, error) { asked = heard; return nil, nil })
	if results, err := Recognize(context.Background(), System, match, nil); err != nil || results != nil || asked != 4*time.Second {
		t.Fatalf("results=%v, err=%v, asked about %v", results, err, asked)
	}
	match = listenTo(t, 3, 0, func(time.Duration) ([]music.Recognized, error) { t.Error("asked about silence"); return nil, nil })
	if _, err := Recognize(context.Background(), System, match, nil); !errors.Is(err, ErrNoAudio) {
		t.Fatalf("err=%v", err)
	}
}

// A network that fails only as the first is asked does not end the listening.
func TestListensThroughAFailure(t *testing.T) {
	n := 0
	match := listenTo(t, 0, 30, func(time.Duration) ([]music.Recognized, error) {
		if n++; n == 1 {
			return nil, errors.New("offline")
		}
		return []music.Recognized{{Track: music.Track{Source: "netease", ID: "19", Name: "Nineteen"}}}, nil
	})
	if results, err := Recognize(context.Background(), System, match, nil); err != nil || len(results) != 1 || n < 2 {
		t.Fatalf("results=%v, err=%v after %d asks", results, err, n)
	}
}

// A device that cannot be opened says which way.
func TestListeningFailures(t *testing.T) {
	match := listenTo(t, 0, 0, nil)
	for _, want := range []error{ErrDenied, ErrNoDevice} {
		capture = func(context.Context, Source, func([]float32, int)) error { return want }
		if _, err := Recognize(context.Background(), Microphone, match, nil); !errors.Is(err, want) || errors.Is(err, ErrCapture) {
			t.Fatalf("err=%v, want %v", err, want)
		}
	}
	capture = func(context.Context, Source, func([]float32, int)) error { return errors.New("broken") }
	if _, err := Recognize(context.Background(), System, match, nil); !errors.Is(err, ErrCapture) {
		t.Fatalf("err=%v, want %v", err, ErrCapture)
	}
}

// A song heard has gone on playing since, to its end.
func TestPositionGoesOn(t *testing.T) {
	at := 75 * time.Second
	heard := time.Now()
	r := Result{Track: music.Track{Duration: 100_000}, Start: &at, HeardAt: heard}
	if p, ok := r.Position(heard.Add(10 * time.Second)); !ok || p != 85*time.Second {
		t.Fatalf("position %v", p)
	}
	if p, ok := r.Position(heard.Add(time.Minute)); !ok || p != at {
		t.Fatalf("past its end, position %v", p)
	}
	if _, ok := (Result{}).Position(heard); ok {
		t.Fatal("an unknown position became one")
	}
}
