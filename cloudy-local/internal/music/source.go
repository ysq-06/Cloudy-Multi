package music

import "context"

// Info is how a source introduces itself.
type Info struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// Qualities are the levels of audio it offers, the lowest first. The
	// app shows them as they are named and keeps the one chosen by its ID.
	Qualities []Quality `json:"qualities,omitempty"`
	// Extensions are the groups of ext.go it does, and their versions.
	Extensions map[string]int `json:"extensions,omitempty"`
	// Official says Cloudy's own signature is on it: such a source alone
	// may take over what Cloudy kept before it, as its session.
	Official bool `json:"official,omitempty"`
}

// Source is where music comes from: what mygo-music's plugins do, for any
// source, and Ext for what only some do. Everything but Info, Can and Ext
// may take a while and is called off the main thread, its ctx cancelled
// once the answer is no longer wanted. A source that doesn't do something
// answers ErrUnsupported, and Can says so beforehand, by the name of its
// plugin's function ("lyrics", "like"), for the views to leave it out.
type Source interface {
	Info() Info
	Can(what string) bool
	// Ext is what the source does of Cloudy's own: nil fields for what it
	// doesn't.
	Ext() *Ext

	SignIn(ctx context.Context, prompt func(SignInPrompt)) (*Account, error)
	SignOut(ctx context.Context) error
	Account(ctx context.Context) (*Account, error)

	Search(ctx context.Context, query string, kind SearchKind, limit, offset int) (*SearchResult, error)
	Suggest(ctx context.Context, query string) ([]string, error)
	Playlists(ctx context.Context) ([]Playlist, error)
	Playlist(ctx context.Context, id string) (*Playlist, error)
	Album(ctx context.Context, id string) (*AlbumPage, error)
	Artist(ctx context.Context, id string) (*ArtistPage, error)
	Liked(ctx context.Context, offset int) (*Page, error)
	Recent(ctx context.Context) ([]Track, error)

	IsLiked(ctx context.Context, ids []string) (map[string]bool, error)
	Like(ctx context.Context, id string, on bool) error
	LikeEpisode(ctx context.Context, id string, on bool) error

	CreatePlaylist(ctx context.Context, name string) (*Playlist, error)
	RenamePlaylist(ctx context.Context, id, name string) error
	DeletePlaylist(ctx context.Context, id string) error
	AddToPlaylist(ctx context.Context, id string, trackIDs []string) error
	RemoveFromPlaylist(ctx context.Context, id string, trackIDs []string) error
	SavePlaylist(ctx context.Context, id string, on bool) error

	FollowArtist(ctx context.Context, id string, on bool) error
	SaveAlbum(ctx context.Context, id string, on bool) error
	SavedAlbums(ctx context.Context, offset int) (*AlbumList, error)

	Shows(ctx context.Context) ([]Show, error)
	Show(ctx context.Context, id string, offset int) (*ShowPage, error)
	SubscribeShow(ctx context.Context, id string, on bool) error

	Stations(ctx context.Context) ([]Station, error)
	StationNext(ctx context.Context, id string) ([]Track, error)

	Comments(ctx context.Context, trackID string, offset int) (*CommentPage, error)
	LikeComment(ctx context.Context, trackID, commentID string, on bool) error
	PostComment(ctx context.Context, trackID, text string) (*Comment, error)

	Lyrics(ctx context.Context, id string) (*Lyrics, error)
	// Played tells the source a track was heard, for its Recent.
	Played(ctx context.Context, t Track) error

	// Stream answers audio for a track at quality, one of Info's, or the
	// best it has below it.
	Stream(ctx context.Context, id, quality string) (*Stream, error)
}

// SignInPrompt is what a source wants shown while the listener signs in.
type SignInPrompt struct {
	// QR is what to show as a QR code, for signing in from a phone.
	QR string `json:"qr,omitempty"`
	// QRImage is the code as a picture, for a service that answers one
	// and not what it says: a PNG or JPEG in base64, or a data: URL of it.
	QRImage string `json:"qrImage,omitempty"`
	// Scanned says someone scanned it, and confirms on their phone.
	Scanned bool `json:"scanned,omitempty"`
	// Text says what to do, or how it's going.
	Text string `json:"text,omitempty"`
	// Avatar and Name are who scanned it, once someone has.
	Avatar string `json:"avatar,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Unsupported answers ErrUnsupported to all of a Source but Info, Can and
// Ext, for a source to embed and override what it does.
type Unsupported struct{}

func (Unsupported) SignIn(context.Context, func(SignInPrompt)) (*Account, error) {
	return nil, ErrUnsupported
}
func (Unsupported) SignOut(context.Context) error                     { return ErrUnsupported }
func (Unsupported) Account(context.Context) (*Account, error)         { return nil, ErrUnsupported }
func (Unsupported) Suggest(context.Context, string) ([]string, error) { return nil, ErrUnsupported }
func (Unsupported) Search(context.Context, string, SearchKind, int, int) (*SearchResult, error) {
	return nil, ErrUnsupported
}
func (Unsupported) Playlists(context.Context) ([]Playlist, error)       { return nil, ErrUnsupported }
func (Unsupported) Playlist(context.Context, string) (*Playlist, error) { return nil, ErrUnsupported }
func (Unsupported) Album(context.Context, string) (*AlbumPage, error)   { return nil, ErrUnsupported }
func (Unsupported) Artist(context.Context, string) (*ArtistPage, error) { return nil, ErrUnsupported }
func (Unsupported) Liked(context.Context, int) (*Page, error)           { return nil, ErrUnsupported }
func (Unsupported) Recent(context.Context) ([]Track, error)             { return nil, ErrUnsupported }
func (Unsupported) IsLiked(context.Context, []string) (map[string]bool, error) {
	return nil, ErrUnsupported
}
func (Unsupported) Like(context.Context, string, bool) error        { return ErrUnsupported }
func (Unsupported) LikeEpisode(context.Context, string, bool) error { return ErrUnsupported }
func (Unsupported) CreatePlaylist(context.Context, string) (*Playlist, error) {
	return nil, ErrUnsupported
}
func (Unsupported) RenamePlaylist(context.Context, string, string) error  { return ErrUnsupported }
func (Unsupported) DeletePlaylist(context.Context, string) error          { return ErrUnsupported }
func (Unsupported) AddToPlaylist(context.Context, string, []string) error { return ErrUnsupported }
func (Unsupported) RemoveFromPlaylist(context.Context, string, []string) error {
	return ErrUnsupported
}
func (Unsupported) SavePlaylist(context.Context, string, bool) error     { return ErrUnsupported }
func (Unsupported) FollowArtist(context.Context, string, bool) error     { return ErrUnsupported }
func (Unsupported) SaveAlbum(context.Context, string, bool) error        { return ErrUnsupported }
func (Unsupported) SavedAlbums(context.Context, int) (*AlbumList, error) { return nil, ErrUnsupported }
func (Unsupported) Shows(context.Context) ([]Show, error)                { return nil, ErrUnsupported }
func (Unsupported) Show(context.Context, string, int) (*ShowPage, error) { return nil, ErrUnsupported }
func (Unsupported) SubscribeShow(context.Context, string, bool) error    { return ErrUnsupported }
func (Unsupported) Stations(context.Context) ([]Station, error)          { return nil, ErrUnsupported }
func (Unsupported) StationNext(context.Context, string) ([]Track, error) { return nil, ErrUnsupported }
func (Unsupported) Comments(context.Context, string, int) (*CommentPage, error) {
	return nil, ErrUnsupported
}
func (Unsupported) LikeComment(context.Context, string, string, bool) error { return ErrUnsupported }
func (Unsupported) PostComment(context.Context, string, string) (*Comment, error) {
	return nil, ErrUnsupported
}
func (Unsupported) Lyrics(context.Context, string) (*Lyrics, error) { return nil, ErrUnsupported }
func (Unsupported) Played(context.Context, Track) error             { return ErrUnsupported }
func (Unsupported) Stream(context.Context, string, string) (*Stream, error) {
	return nil, ErrUnsupported
}
