package multi

import (
	"context"

	"netease-music-mygo/internal/legacymusic"
)

// QQSuggestions uses only the QQ provider's public suggestions.
func (b *Bridge) QQSuggestions(ctx context.Context, query string) ([]string, error) {
	p, ok := b.providerOf("qq").(interface {
		Suggestions(context.Context, string) ([]string, error)
	})
	if !ok {
		return nil, music.ErrNotSupported
	}
	return p.Suggestions(ctx, query)
}
