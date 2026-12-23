package app

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"netease-music-mygo/internal/music"
	"netease-music-mygo/internal/source/lx"
	"testing"
)

func TestLXProbeOnlyReportsWorkingTiers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head := make([]byte, 64)
		copy(head, "fLaC")
		head[7] = 34
		binary.BigEndian.PutUint64(head[18:], uint64(44100)<<44|uint64(15)<<36)
		w.Header().Set("Content-Range", "bytes 0-63/30000000")
		w.WriteHeader(206)
		_, _ = w.Write(head)
	}))
	defer srv.Close()
	script := `
 lx.send(lx.EVENT_NAMES.inited,{sources:{tx:{qualitys:['128k','flac','hires'],actions:['musicUrl']}}})
 lx.on(lx.EVENT_NAMES.request,({source,info})=>{
 if(source!=='tx'||info.musicInfo.strMediaMid!=='media'||info.type==='128k')throw Error('not supported')
 return Promise.resolve('` + srv.URL + `/'+info.type+'.flac')
 })
 `
	src := lx.NewRefSource(lx.Entry{ID: "fixture", Enabled: true, Script: script})
	song := music.Track{Source: "qq", ID: "123|media", Name: "Track", Duration: 180000}
	resolver := peerTrackResolver{ref: song.Ref(), song: song}
	id := resolver.lxTarget(t.Context(), src, nil)
	opts := probeSourceTiersForTrack(t.Context(), src, id, song)
	if len(opts) != 1 || opts[0].Level != "lossless" || !opts[0].Verified || cleanPeerTrackID(src.SourceID(), opts[0].TrackID) != id {
		t.Fatalf("options: %+v", opts)
	}
	if src.TierStats("qq", "hires").Matched != 0 || src.TierStats("qq", "lossless").Matched != 1 {
		t.Fatal("tier mismatch")
	}
}
