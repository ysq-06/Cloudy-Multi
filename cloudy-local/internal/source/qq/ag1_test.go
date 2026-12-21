package qq

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"netease-music-mygo/internal/legacymusic"
)

func TestZZCSignMatchesQMWEBFixtures(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
	}{
		{"123", "zzcec1b555gzqzg7laztguyjl2bu20r6x1w50c55f60"},
		{"hello world", "zzcfb3415bc4nfoxmd9uik71mkomtubjfjp141a1cbbcc"},
		{"jixun.uk", "zzcf47b78apso27mjjbbzgbof0szikfkvyqc7fc3a2b5"},
	} {
		if got := zzcSign([]byte(tc.input)); got != tc.want {
			t.Errorf("zzcSign(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestAG1RequestRoundTrip(t *testing.T) {
	plain := []byte(`{"hello":"ag1!"}`)
	encrypted, err := encodeAG1Request(plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeAG1Request(encrypted)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("AG1 round trip = %q, %v", got, err)
	}
}

func TestLikedPlaylistMutationUsesSignedAG1(t *testing.T) {
	var gotURL, gotContentType, gotCookie string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		gotContentType = r.Header.Get("Content-Type")
		gotCookie = r.Header.Get("Cookie")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request: %v", err)
		}
		plain, err := decodeAG1Request(raw)
		if err != nil {
			t.Fatalf("decode signed request: %v", err)
		}
		if err := json.Unmarshal(plain, &gotBody); err != nil {
			t.Fatalf("decode JSON request: %v", err)
		}
		_, _ = w.Write(encodeAG1Response([]byte(`{"code":0,"req_0":{"code":0,"data":{"retCode":0}}}`)))
	}))
	defer srv.Close()
	old := signedMutationURL
	signedMutationURL = srv.URL
	t.Cleanup(func() { signedMutationURL = old })

	client := New("uin=123456; qm_keyst=TEST_KEY; tmeLoginType=2")
	track := music.Track{ID: "qq-mid", Extra: map[string]string{SongNumberKey: "123456789"}}
	if err := client.AddSongsToPlaylist(context.Background(), LikedDirID, []music.Track{track}); err != nil {
		t.Fatalf("AddSongsToPlaylist failed: %v", err)
	}
	if !strings.Contains(gotURL, "encoding=ag-1") || !strings.Contains(gotURL, "sign=zzc") || gotContentType != "application/json" {
		t.Fatalf("request was not signed/encrypted: url=%q content-type=%q", gotURL, gotContentType)
	}
	if !strings.Contains(gotCookie, "qm_keyst=TEST_KEY") {
		t.Fatalf("request omitted QQ cookie: %q", gotCookie)
	}
	req0 := gotBody["req_0"].(map[string]any)
	if req0["module"] != "music.musicasset.PlaylistDetailWrite" || req0["method"] != "AddSonglist" {
		t.Fatalf("unexpected playlist request: %+v", req0)
	}
	comm := gotBody["comm"].(map[string]any)
	if comm["cv"] != float64(4747474) || comm["g_tk"] == nil || comm["authst"] != "TEST_KEY" {
		t.Fatalf("missing signed account context: %+v", comm)
	}
	if comm["tmeLoginType"] != float64(2) {
		t.Fatalf("login type was not sent to the signed endpoint: %+v", comm)
	}
}
