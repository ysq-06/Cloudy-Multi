package app

import (
	"testing"

	"netease-music-mygo/internal/netease"
)

func TestVIPBadgeModes(t *testing.T) {
	a := &app{settings: defaultSettings()}

	neVIP := netease.Track{
		ID:        1001,
		Name:      "NetEase VIP",
		Privilege: &netease.Privilege{ID: 1001, Pl: 0},
	}
	neFree := netease.Track{
		ID:        1002,
		Name:      "NetEase Free",
		Privilege: &netease.Privilege{ID: 1002, Pl: 320000},
	}
	qqAdapted := registerQQSocialTrack(t)
	qqAdapted.Privilege = &netease.Privilege{ID: qqAdapted.ID, Pl: 0}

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
		if got := a.showVIPBadge(qqAdapted); got != tc.wantQQVIP {
			t.Errorf("mode=%q qqVIP got %v, want %v", tc.mode, got, tc.wantQQVIP)
		}
	}
}
