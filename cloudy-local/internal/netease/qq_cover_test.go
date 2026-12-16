package netease

import "testing"

func TestSizedQQCover(t *testing.T) {
	const (
		qqCover    = "https://y.qq.com/music/photo_new/T002R300x300M0000024bjiL2aocxT.jpg"
		qqCover500 = "https://y.qq.com/music/photo_new/T002R500x500M0000024bjiL2aocxT.jpg"
		qqCover800 = "https://y.qq.com/music/photo_new/T002R800x800M0000024bjiL2aocxT.jpg"
		qqCDNURL   = "http://Y.GTIMG.CN/music/photo_new/T002R300x300M0000024bjiL2aocxT.jpg?v=a%2Bb&k=2"
		qqCDN800   = "http://Y.GTIMG.CN/music/photo_new/T002R800x800M0000024bjiL2aocxT.jpg?v=a%2Bb&k=2"
		ncmCover   = "http://p1.music.126.net/song.jpg"
	)
	for _, tc := range []struct {
		pic  string
		n    int
		want string
	}{
		{qqCover, 120, qqCover},
		{qqCover500, 399, qqCover500},
		{qqCover, 400, qqCover800},
		{qqCover, 600, qqCover800},
		{qqCover500, 1000, qqCover800},
		{qqCDNURL, 120, qqCDNURL},
		{qqCDNURL, 600, qqCDN800},
		{ncmCover, 600, "https://p1.music.126.net/song.jpg?param=600y600"},
		{"https://y.qq.com.example.test/song.jpg", 600, "https://y.qq.com.example.test/song.jpg?param=600y600"},
		{"", 600, ""},
	} {
		if got := Sized(tc.pic, tc.n); got != tc.want {
			t.Errorf("Sized(%q, %d) = %q, want %q", tc.pic, tc.n, got, tc.want)
		}
	}
}
