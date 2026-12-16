package netease

import "testing"

func TestNormalizeMD5AndStreamFromSongURLData(t *testing.T) {
	if got := normalizeMD5(" FE37CCCD207D9C8803AF6E5B823B02CA "); got != "fe37cccd207d9c8803af6e5b823b02ca" {
		t.Fatalf("normalizeMD5 = %q", got)
	}
	for _, bad := range []string{"", "1234", "fe37cccd207d9c8803af6e5b823b02cz"} {
		if got := normalizeMD5(bad); got != "" {
			t.Fatalf("normalizeMD5(%q) = %q, want empty", bad, got)
		}
	}

	st, err := streamFromSongURLData(200, songURLData{
		Code:  200,
		URL:   "http://m701.music.126.net/a/b.flac",
		Size:  123456,
		Type:  "flac",
		Level: "jymaster",
		MD5:   " FE37CCCD207D9C8803AF6E5B823B02CA ",
	}, "jymaster")
	if err != nil {
		t.Fatalf("streamFromSongURLData: %v", err)
	}
	if st.MD5 != "fe37cccd207d9c8803af6e5b823b02ca" {
		t.Fatalf("Stream.MD5 = %q", st.MD5)
	}
}
