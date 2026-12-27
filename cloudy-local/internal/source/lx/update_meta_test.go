package lx

import (
	"testing"
)

func TestParseScriptUpdateMetadata(t *testing.T) {
	script := `/*!
 * @name Demo LX Source
 * @version 2.1.0
 * @homepage https://example.com/demo
 * @updateUrl https://example.com/demo/source.js
 */
const { EVENT_NAMES, on, send } = globalThis.lx;
on(EVENT_NAMES.request, async () => 'https://cdn.example/a.mp3');
`
	parsed, err := ParseScript(script)
	if err != nil {
		t.Fatalf("ParseScript: %v", err)
	}
	if parsed.Version != "2.1.0" {
		t.Fatalf("Version = %q, want 2.1.0", parsed.Version)
	}
	if parsed.Homepage != "https://example.com/demo" {
		t.Fatalf("Homepage = %q, want https://example.com/demo", parsed.Homepage)
	}
	if parsed.UpdateURL != "https://example.com/demo/source.js" {
		t.Fatalf("UpdateURL = %q, want https://example.com/demo/source.js", parsed.UpdateURL)
	}
}

func TestNormalizeUpdateURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://example.com/a.js", "https://example.com/a.js"},
		{"  https://raw.githubusercontent.com/u/r/main/s.js  ", "https://raw.githubusercontent.com/u/r/main/s.js"},
		{"http://example.com/a.js", ""},
		{"", ""},
		{"   ", ""},
		{"://bad", ""},
		{"https:///nohost.js", ""},
	}
	for _, tc := range cases {
		if got := NormalizeUpdateURL(tc.in); got != tc.want {
			t.Errorf("NormalizeUpdateURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBundleRoundTripsUpdateMetadata(t *testing.T) {
	entries := []Entry{
		{
			ID:        "lx-demo",
			Name:      "Demo",
			Script:    "const { on } = globalThis.lx;",
			Enabled:   true,
			UpdateURL: " https://example.com/demo.js ",
			Homepage:  " https://example.com/ ",
			Version:   " 1.2.3 ",
			UpdatedAt: " 2026-12-27T21:00:00Z ",
		},
	}
	raw, err := MarshalBundle([]string{SourceNetease, SourceQQ, "lx-demo"}, entries)
	if err != nil {
		t.Fatalf("MarshalBundle: %v", err)
	}
	bundle, err := ParseBundle(raw)
	if err != nil {
		t.Fatalf("ParseBundle: %v", err)
	}
	if len(bundle.LXSources) != 1 {
		t.Fatalf("got %d entries, want 1", len(bundle.LXSources))
	}
	got := bundle.LXSources[0]
	if got.UpdateURL != "https://example.com/demo.js" ||
		got.Homepage != "https://example.com/" ||
		got.Version != "1.2.3" ||
		got.UpdatedAt != "2026-12-27T21:00:00Z" {
		t.Fatalf("unexpected round-tripped entry: %+v", got)
	}
}

func TestMaxJSHTTPRequestsRaised(t *testing.T) {
	if maxJSHTTPRequests < 32 {
		t.Fatalf("maxJSHTTPRequests = %d, want >= 32", maxJSHTTPRequests)
	}
}
