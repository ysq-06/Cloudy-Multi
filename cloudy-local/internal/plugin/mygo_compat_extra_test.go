package plugin

import (
	"encoding/json"
	"testing"
)

func TestMyGoSearchResultDecodesNonStringExtra(t *testing.T) {
	raw := `{
		"tracks": [{
			"id": "12345",
			"name": "Test Song",
			"artists": [{"id": "1", "name": "Artist"}],
			"album": {"id": "2", "name": "Album", "imageUrl": "https://img.example/a.jpg"},
			"duration": 180000,
			"extra": {
				"fee": 1,
				"score": 99.5,
				"vip": true,
				"tag": "hq",
				"empty": null,
				"nested": {"ignored": true}
			}
		}],
		"more": false,
		"total": 1
	}`
	var sr mygoSearchResult
	if err := json.Unmarshal([]byte(raw), &sr); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if len(sr.Tracks) != 1 {
		t.Fatalf("tracks = %d, want 1", len(sr.Tracks))
	}
	ex := sr.Tracks[0].Extra
	if ex["fee"] != "1" || ex["score"] != "99.5" || ex["vip"] != "true" || ex["tag"] != "hq" {
		t.Fatalf("unexpected extra map: %#v", ex)
	}
	if _, ok := ex["empty"]; ok {
		t.Fatalf("expected null extra key to be omitted: %#v", ex)
	}
	if _, ok := ex["nested"]; ok {
		t.Fatalf("expected nested object extra key to be omitted: %#v", ex)
	}
}
