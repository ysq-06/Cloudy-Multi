package app

import (
	"testing"

	"netease-music-mygo/internal/music"
)

func TestVIPBadgeModes(t *testing.T) {
	a := &app{settings: defaultSettings()}

	neVIP := music.Track{
		Source:      music.NetEase,
		ID:          "1001",
		Name:        "NetEase VIP",
		Unavailable: true,
		Badges:      []string{music.BadgeVIP},
	}
	neFree := music.Track{
		Source: music.NetEase,
		ID:     "1002",
		Name:   "NetEase Free",
	}
	qqVIP := music.Track{
		Source:      "qq",
		ID:          "0039MnYb0qxYhV",
		Name:        "QQ VIP",
		Unavailable: true,
		Badges:      []string{music.BadgeVIP},
	}

	cases := []struct {
		mode       string
		wantNEVIP  bool
		wantNEFree bool
		wantQQVIP  bool
	}{
		{"all", true, false, true},
		{"", true, false, true},
		{"unknown", true, false, true},
		{"qq", false, false, true},
		{"netease", true, false, false},
		{"none", false, false, false},
	}

	for _, tc := range cases {
		a.settings.VIPBadgeMode = tc.mode
		if got := a.showVIPBadge(neVIP); got != tc.wantNEVIP {
			t.Errorf("mode=%q neVIP got %v, want %v", tc.mode, got, tc.wantNEVIP)
		}
		if got := a.showVIPBadge(neFree); got != tc.wantNEFree {
			t.Errorf("mode=%q neFree got %v, want %v", tc.mode, got, tc.wantNEFree)
		}
		if got := a.showVIPBadge(qqVIP); got != tc.wantQQVIP {
			t.Errorf("mode=%q qqVIP got %v, want %v", tc.mode, got, tc.wantQQVIP)
		}
	}
}
