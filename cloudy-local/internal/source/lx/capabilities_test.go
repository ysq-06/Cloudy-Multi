package lx

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestPlatformQualityHandshake(t *testing.T) {
	script := `
 const {send,on,EVENT_NAMES}=globalThis.lx
 send(EVENT_NAMES.inited,{status:true,sources:{
 tx:{actions:["musicUrl"],qualitys:["flac","hires","jymaster"]},
 wy:{actions:["musicUrl"],qualities:["128k","flac24bit"]},
 kg:{actions:["lyric"],qualitys:["flac"]},
 kw:{actions:["musicUrl"],qualitys:["320k"]},
 mg:{actions:["musicUrl"],qualitys:["flac"]}
 }})
 on(EVENT_NAMES.request,({source,info})=>{
 if(source==="tx" && (info.musicInfo.songmid!=="123"||info.musicInfo.strMediaMid!=="abc"||info.musicInfo.title!=="track"))throw Error("metadata")
 return Promise.resolve("https://cdn.example/"+source+"/"+info.type+".flac")
 })
 `
	r := NewRefSource(Entry{ID: "demo", Enabled: true, Script: script})
	ctx := WithTrackMeta(t.Context(), TrackMeta{Name: "track"})
	if ps := r.AvailablePlatforms(ctx); !slices.Equal(ps, []string{"netease", "qq", "kuwo", "migu"}) {
		t.Fatal(ps)
	}
	if qs := r.Levels(ctx, PlatformTrack("qq", "123|abc")); len(qs) != 3 || qs[2].ID != "jymaster" {
		t.Fatal(qs)
	}
	for _, tc := range []struct{ p, id, q, wire string }{
		{"qq", "123|abc", "flac24bit", "tx/hires"}, {"qq", "123|abc", "master", "tx/jymaster"}, {"netease", "456", "hires", "wy/flac24bit"}, {"migu", "77", "lossless", "mg/flac"},
	} {
		st, err := r.Stream(ctx, PlatformTrack(tc.p, tc.id), tc.q)
		if err != nil || st.URL != "https://cdn.example/"+tc.wire+".flac" {
			t.Fatal(tc, st, err)
		}
	}
	if _, err := r.Stream(ctx, PlatformTrack("netease", "123"), "master"); err == nil {
		t.Fatal("unsupported tier")
	}
	if _, err := r.Stream(ctx, PlatformTrack("kugou", "abc"), "flac"); err == nil {
		t.Fatal("lyrics-only source")
	}
	if stat := r.TierStats("qq", "hires"); stat.Attempts != 1 || stat.Matched != 1 {
		t.Fatal(stat)
	}
}
func TestFLACFactsAndCache(t *testing.T) {
	old := VerifyStreamURL
	VerifyStreamURL = defaultVerifyStreamURL
	defer func() { VerifyStreamURL = old }()
	for _, tc := range []struct {
		rate, bits uint64
		want       string
	}{{44100, 16, "flac"}, {96000, 24, "flac24bit"}} {
		head := make([]byte, 64)
		copy(head, "fLaC")
		head[7] = 34
		binary.BigEndian.PutUint64(head[18:], tc.rate<<44|(tc.bits-1)<<36)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-63/30000000")
			w.WriteHeader(206)
			_, _ = w.Write(head)
		}))
		for range 2 {
			st, err := finalizeStreamResult(t.Context(), srv.URL+"/hires.flac", "flac24bit", 180000)
			if err != nil || st.Quality != tc.want || st.SampleRate != int(tc.rate) || st.BitDepth != int(tc.bits) || st.BitRate != 1333333 {
				t.Fatal(st, err)
			}
		}
		srv.Close()
	}
}
