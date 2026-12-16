package player

import (
	"context"
	"errors"
	"time"

	"netease-music-mygo/internal/netease"
)

// QualitySQ is the experimental QQ selection, not a NetEase preference.
const QualitySQ = "lossless"

const sqTimeout = 8 * time.Second

var (
	ErrSQNoTrack      = errors.New("QQ SQ: no current QQ track")
	ErrSQUnavailable  = errors.New("QQ SQ: no strict SQ stream")
	ErrSQInvalidAudio = errors.New("QQ SQ: not decodable FLAC audio")
	ErrSQNetwork      = errors.New("QQ SQ: could not download audio")
	ErrSQStale        = errors.New("QQ SQ: track changed")
)

// ResolveSQStream is the strict, authorized QQ route. The bridge sets it at
// startup; it must not fall back to a different source or quality.
var ResolveSQStream func(context.Context, int64) (*netease.Stream, error)

type sqCheck struct{ cancel context.CancelFunc }

// CancelSQ abandons a pending explicit quality selection without invoking
// its callback. Like other Player methods, it runs on the main thread.
func (p *Player) CancelSQ() {
	if check := p.sq; check != nil {
		p.sq = nil
		check.cancel()
	}
}

// TrySQ validates the currently selected QQ track without touching playback.
// On success it installs the already-open decoder at the current position and
// calls done(nil) so the caller can commit its preference. Explicit
// cancellation (or a newer TrySQ) suppresses the old callback.
func (p *Player) TrySQ(done func(error)) {
	p.CancelSQ()
	if p.track == nil || p.track.LocalPath != "" || !isQQTrack(p.track.ID) {
		done(ErrSQNoTrack)
		return
	}
	t, gen := *p.track, p.gen
	ctx, cancel := context.WithTimeout(context.Background(), sqTimeout)
	check := &sqCheck{cancel: cancel}
	p.sq = check
	go func() {
		info, s, err := openSQ(ctx, t.ID)
		cancel()
		p.post(func() {
			if p.sq != check {
				if s != nil {
					s.Close()
				}
				return
			}
			p.sq = nil
			if p.gen != gen || p.track == nil || p.track.ID != t.ID {
				if s != nil {
					s.Close()
				}
				done(ErrSQStale)
				return
			}
			if err != nil {
				done(err)
				return
			}
			if dl, _ := s.source(); dl.errSnapshot() != nil {
				s.Close()
				done(ErrSQNetwork)
				return
			}

			// A preload of the next QQ track may have used the old preference.
			if n := p.pre; n != nil && isQQTrack(n.id) {
				p.pre = nil
				n.discard()
			}
			pos, again, alreadyTold := p.Position(), p.Again(), p.heardGen == p.gen
			p.stop()
			if again {
				p.again = p.gen + 1
			}
			if alreadyTold {
				p.heardGen = p.gen
			}
			if !p.lyricsLoaded {
				p.showLyrics(t, startLyrics(t))
			}
			if p.coverOf != t.ID || p.cover == nil {
				p.RefreshCover()
			}
			p.pending, p.err = pos, ""
			p.opened(p.gen, t, info, s, nil, 0, 1, 0)
			done(nil)
		})
	}()
}

// openSQ reads from the same spool that will feed playback. It must neither
// trust MIME/URL metadata nor save an unverified item to the cache.
func openSQ(ctx context.Context, id int64) (*netease.Stream, stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if ResolveSQStream == nil {
		return nil, nil, ErrSQUnavailable
	}
	info, err := ResolveSQStream(ctx, id)
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if err != nil {
		return nil, nil, err // the strict resolver returns controlled errors
	}
	if info == nil || info.Source != "qq" || info.Level != QualitySQ || info.Type != "flac" || info.URL == "" || info.Path != "" {
		return nil, nil, ErrSQUnavailable
	}
	dl := (*Cache)(nil).download(id, info)
	stop := context.AfterFunc(ctx, dl.Close)
	s, err := decodeSQ(dl)
	if !stop() || ctx.Err() != nil {
		dl.Close()
		return nil, nil, ctx.Err()
	}
	if downloadErr := dl.errSnapshot(); downloadErr != nil {
		dl.Close()
		return nil, nil, ErrSQNetwork
	}
	if err != nil {
		dl.Close()
		return nil, nil, err
	}
	return info, s, nil
}

// decodeSQ requires valid native FLAC metadata and at least one whole decoded
// frame (including its CRC), leaving its PCM ready to read from sample zero.
func decodeSQ(dl *download) (*flacStream, error) {
	s, err := openFLACStream(dl)
	if err != nil {
		return nil, ErrSQInvalidAudio
	}
	f, err := s.parse(s.r)
	if err != nil || f.BlockSize == 0 || len(f.Subframes) != int(s.info.NChannels) ||
		f.SampleRate != s.info.SampleRate || f.BitsPerSample != s.info.BitsPerSample || f.SampleNumber() != 0 {
		return nil, ErrSQInvalidAudio
	}
	s.decode(f)
	if len(s.pend) == 0 {
		return nil, ErrSQInvalidAudio
	}
	return s, nil
}
