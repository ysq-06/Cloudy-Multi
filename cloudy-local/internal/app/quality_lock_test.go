package app

import (
	"testing"

	"netease-music-mygo/internal/netease"
)

// Multi-source playback allows choosing any quality tier even when signed out
// or without a NetEase VIP membership; VIP/SVIP badges stay informational while
// playback falls back to the highest available tier.
func TestQualityLockedByMembership(t *testing.T) {
	a := newTestApp()
	a.profile = nil
	for _, lvl := range []string{"standard", "higher", "exhigh", "lossless", "hires", "jymaster"} {
		if why := a.levelLocked(lvl); why != "" {
			t.Errorf("signed out: level %q unexpectedly locked: %q", lvl, why)
		}
	}
	a.profile = &netease.Profile{UserID: 1}
	a.vipKnown, a.vip = true, nil
	for _, lvl := range []string{"lossless", "hires", "jymaster"} {
		if why := a.levelLocked(lvl); why != "" {
			t.Errorf("no membership: level %q unexpectedly locked: %q", lvl, why)
		}
	}
	a.vip = []netease.Membership{{Name: "音乐包"}}
	for _, act := range a.qualityAction(nil).sub[0] {
		if act.locked != "" {
			t.Errorf("menu unexpectedly locked %q: %q", act.label, act.locked)
		}
	}
}

// A song of the cloud drive streams as uploaded, so its menu hides VIP tags;
// another song keeps informational VIP/SVIP tags without hard-locking clicks.
func TestCloudSongQualityOpen(t *testing.T) {
	a := newTestApp()
	a.profile = &netease.Profile{UserID: 1}
	a.vipKnown, a.vip = true, nil
	cloud := &netease.Track{ID: 1, Privilege: &netease.Privilege{ID: 1, Pl: 320000, Cs: true}}
	for _, act := range a.qualityAction(cloud).sub[0] {
		if act.locked != "" || act.tag != "" {
			t.Errorf("cloud song: %s locked %q, tagged %q", act.label, act.locked, act.tag)
		}
	}
	other := &netease.Track{ID: 2, Privilege: &netease.Privilege{ID: 2, Pl: 320000, St: 0}}
	tagged := 0
	for _, act := range a.qualityAction(other).sub[0] {
		if act.locked != "" {
			t.Errorf("other song: %s unexpectedly locked %q", act.label, act.locked)
		}
		if act.tag != "" {
			tagged++
		}
	}
	if tagged == 0 {
		t.Error("another song: expected informational VIP/SVIP tags")
	}
}
