package app

import (
	"cmp"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/music"
)

// The memberships of who is signed in, as their source tells them, and the
// marks that show them and the qualities that need one, each in the color
// the source gives it (display-only for third-party sources in Cloudy Multi).

// The black and gold of NetEase's vinyl memberships.
const (
	vinylBlack = "#2b2622"
	vinylGold  = "#ecca90"
)

// planTag is a small mark of a membership: by a quality that needs it, or by
// the listener's name. It is filled with color, or grey where that is none.
func planTag(c *ui.Context, text, color string, size float32) ui.Element {
	bg, ok := hexColor(color)
	if !ok {
		bg = neutralColor
	}
	return ui.Text(c, text).FontSize(size).FontWeight(800).LetterSpacing(0.2).LineHeight(1.25).TextColor(planInk(bg)).Background(bg).
		Padding(0, size/2).Radius(4).MaxWidth(size * 11).Shrink(0).SingleLine()
}

// planInk chooses legible ink on bg using WCAG contrast (gold on vinyl black).
func planInk(bg ui.Color) ui.Color {
	if black, _ := hexColor(vinylBlack); bg == black {
		return ui.Hex("#f0d3a0")
	}
	dark := bg.Mix(ui.RGB(0, 0, 0), 0.85)
	if planContrast(white, bg) >= planContrast(dark, bg) {
		return white
	}
	return dark
}

func planContrast(a, b ui.Color) float64 {
	rel := func(c ui.Color) float64 {
		lin := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
	}
	la, lb := rel(a)+0.05, rel(b)+0.05
	return math.Max(la, lb) / math.Min(la, lb)
}

// namedPlans fills default ID and color for NetEase vinyl plans that omit them.
func namedPlans(plans []music.MemberPlan) []music.MemberPlan {
	plans = slices.Clone(plans)
	for i := range plans {
		p := &plans[i]
		id, color := "other", vinylBlack
		switch p.Name {
		case "黑胶SVIP":
			id, color = "svip", vinylGold
		case "黑胶VIP":
			id = "vip"
		}
		p.ID, p.Color = cmp.Or(p.ID, id), cmp.Or(p.Color, color)
	}
	return plans
}

// neteaseNeeds is the default membership badge for NetEase's own tiers.
func neteaseNeeds(level string) *music.Needs {
	switch level {
	case "lossless", "hires":
		return &music.Needs{Label: "VIP", Name: "黑胶 VIP", Color: vinylBlack, Plans: []string{"vip", "svip"}}
	case "jymaster":
		return &music.Needs{Label: "SVIP", Name: "黑胶 SVIP", Color: vinylGold, Plans: []string{"svip"}}
	}
	return nil
}

// vipTag is a small mark: "VIP" or "SVIP" by a quality that needs it, or a
// membership by the listener's name. SVIP takes the gold, VIP the black.
func vipTag(c *ui.Context, text string, svip bool) ui.Element {
	return vipTagSized(c, text, svip, 9.5)
}

// vipTagSized is vipTag at size, its height that of a line of it.
func vipTagSized(c *ui.Context, text string, svip bool, size float32) ui.Element {
	color := vinylBlack
	if svip {
		color = vinylGold
	}
	return planTag(c, text, color, size)
}

// levelNeeds is the membership a stream level needs, as NetEase marks it
// in its quality menu: none for the lossy ones.
func levelNeeds(level string) string {
	switch level {
	case "lossless", "hires":
		return "VIP"
	case "jymaster":
		return "SVIP"
	}
	return ""
}

// optionNeeds is what levelNeeds says of the quality a select's option
// names, playing or downloading; "" for any other option.
func optionNeeds(label string) string {
	for _, q := range qualityLevels {
		if q.label == label {
			return levelNeeds(q.level)
		}
	}
	for _, d := range downloadLevels {
		if d.label == label {
			return levelNeeds(d.level)
		}
	}
	return ""
}

// needsTag marks an option that needs a membership.
func needsTag(c *ui.Context, label string) {
	if t := optionNeeds(label); t != "" {
		vipTag(c, t, t == "SVIP")
	}
}

// memberTag marks a membership by the listener's name: its name and level,
// in full, or short where room is short ("SVIP 7").
func memberTag(c *ui.Context, m music.MemberPlan, short bool) ui.Element {
	name := m.Name
	if short {
		name = strings.TrimPrefix(name, "黑胶")
	}
	if m.Level > 0 {
		name += fmt.Sprintf(" %d", m.Level)
		if !short {
			name = m.Name + fmt.Sprintf(" · Lv.%d", m.Level)
		}
	}
	color := m.Color
	if color == "" {
		color = vinylBlack
		if svip(m) {
			color = vinylGold
		}
	}
	if short {
		return planTag(c, name, color, 8.5)
	}
	return planTag(c, name, color, 9.5)
}

// loadMemberships asks the account's source what memberships the listener
// signed in holds, for the account row and the settings: kept for that
// sign-in only.
func (a *app) loadMemberships(prof *music.Account) {
	a.vip = nil
	a.vipKnown = false
	m := accountExtensions().Membership
	if prof == nil || m == nil {
		return
	}
	gen := a.accountGen
	go func() {
		ctx, cancel := sourceContext()
		defer cancel()
		ms, err := m.Memberships(ctx)
		if err != nil {
			log.Printf("vip info: %v", err)
			return
		}
		a.post(func() {
			if gen == a.accountGen {
				a.vip = namedPlans(ms)
				a.vipKnown = true
				a.redraw()
			}
		})
	}()
}

// svip reports whether m is 黑胶SVIP, the one that plays 超清母带.
func svip(m music.MemberPlan) bool { return m.ID == "svip" || m.Name == "黑胶SVIP" }

// levelLocked reports whether a quality level should be blocked from selection.
// Multi-source playback (QQ Music / LX custom sources / automatic fallback) can
// serve lossless/Hi-Res tiers without a NetEase VIP account, and playback
// automatically falls back to the highest playable tier when unavailable, so no
// quality tier is hard-locked here. VIP/SVIP badges remain via levelNeeds.
func (a *app) levelLocked(level string) string {
	_ = level
	return ""
}

var vipBadgeModes = []struct{ mode, label string }{
	{"all", "默认（网易云 + QQ）"},
	{"qq", "仅 QQ"},
	{"netease", "仅网易云"},
	{"none", "不显示"},
}

func normalizeVIPBadgeMode(mode string) string {
	switch mode {
	case "all", "qq", "netease", "none":
		return mode
	default:
		return "all"
	}
}

func (a *app) vipBadgeMode() string {
	return normalizeVIPBadgeMode(a.settings.VIPBadgeMode)
}

func (a *app) showVIPBadge(tr music.Track) bool {
	if !tr.Unavailable && !slices.Contains(tr.Badges, music.BadgeVIP) {
		return false
	}
	switch a.vipBadgeMode() {
	case "none":
		return false
	case "qq":
		return tr.Source == "qq"
	case "netease":
		return tr.Source == music.NetEase || tr.Source == ""
	default:
		return true
	}
}
