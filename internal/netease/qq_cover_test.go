package netease

import "testing"

func TestSizedQQCover(t *testing.T) {
	const (
		qqCover  = "https://y.qq.com/music/photo_new/T002R300x300M0000024bjiL2aocxT.jpg"
		qqCDNURL = "http://Y.GTIMG.CN/music/photo_new/T002R300x300M0000024bjiL2aocxT.jpg?v=a%2Bb&k=2"
		ncmCover = "http://p1.music.126.net/song.jpg"
	)
	for _, tc := range []struct{ pic, want string }{
		{qqCover, qqCover},
		{qqCDNURL, qqCDNURL},
		{ncmCover, "https://p1.music.126.net/song.jpg?param=600y600"},
		{"https://y.qq.com.example.test/song.jpg", "https://y.qq.com.example.test/song.jpg?param=600y600"},
		{"", ""},
	} {
		if got := Sized(tc.pic, 600); got != tc.want {
			t.Errorf("Sized(%q, 600) = %q, want %q", tc.pic, got, tc.want)
		}
	}
}
