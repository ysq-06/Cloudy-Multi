package app

import (
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/picture"
)

// Pictures are sized and fetched as NetEase's client has always done it:
// its CDN's sizes in the URL, and the listener's own files with the size
// asked kept beside the path. A picture of another source says where its
// size goes (music.SizedImage).

// sizedImage is the URL to fetch the picture at u with, px pixels across.
func sizedImage(u string, px int) string {
	if s := music.SizedImage(u, px); s != u {
		return s
	}
	return picture.Sized(u, px)
}

// fetchPicture reads the picture at u, a URL or a file of the listener's.
var fetchPicture = picture.Fetch

// fetchPictureLimited is fetchPicture, reading at most limit bytes where
// limit is above 0.
var fetchPictureLimited = picture.FetchLimited

// pictureSize is the path of a picture of the listener's, and the size
// sizedImage asked of it, or 0.
func pictureSize(u string) (string, int) { return picture.LocalSize(u) }
