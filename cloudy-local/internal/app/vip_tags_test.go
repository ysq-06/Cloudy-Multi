package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

func TestPlanTagColorsAndNamedPlans(t *testing.T) {
	plans := namedPlans([]music.MemberPlan{
		{Name: "黑胶SVIP", Level: 7},
		{Name: "黑胶VIP", Level: 3},
		{ID: "green", Name: "绿钻", Color: "#1db954"},
	})
	if plans[0].ID != "svip" || plans[0].Color != vinylGold || !svip(plans[0]) {
		t.Fatalf("unexpected SVIP plan: %+v", plans[0])
	}
	if plans[1].ID != "vip" || plans[1].Color != vinylBlack || svip(plans[1]) {
		t.Fatalf("unexpected VIP plan: %+v", plans[1])
	}
	if plans[2].ID != "green" || plans[2].Color != "#1db954" {
		t.Fatalf("expected custom plugin plan preserved: %+v", plans[2])
	}
	if ink := planInk(ui.Hex(vinylBlack)); ink != ui.Hex("#f0d3a0") {
		t.Fatalf("expected vinyl gold ink on vinyl black, got %+v", ink)
	}
	if ink := planInk(ui.Hex("#ecca90")); planContrast(ink, ui.Hex("#ecca90")) < 4.5 {
		t.Fatalf("expected legible ink on vinyl gold, got %+v", ink)
	}
	if n := neteaseNeeds("jymaster"); n == nil || n.Label != "SVIP" || n.Color != vinylGold {
		t.Fatalf("unexpected neteaseNeeds(jymaster): %+v", n)
	}
	if n := neteaseNeeds("standard"); n != nil {
		t.Fatalf("expected nil needs for standard, got %+v", n)
	}
}
