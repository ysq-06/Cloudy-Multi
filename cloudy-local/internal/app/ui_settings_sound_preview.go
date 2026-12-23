package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Interactive signal-path hero card for Settings -> 播放 (ported from
// upstream A16 #674). Clicking any node highlights it and reveals its live
// summary & quick action bar right below.

type soundNode int

const (
	soundQuality soundNode = iota
	soundNormalize
	soundEffects
	soundTransition
	soundOutput
)

var soundArts = [...]string{
	soundQuality:    "M0 36 H10 V24 H20 V13 H31 V25 H42 V38 H52 V50 H63 C74 60 80 58 88 40 S104 12 114 24 S124 36 132 36",
	soundNormalize:  "M0 36 H8 M124 36 H132",
	soundEffects:    "M0 36 C16 36 20 50 34 50 S52 16 68 16 S92 30 100 40 S118 36 132 36",
	soundTransition: "M0 36 C10 36 10 16 24 16 H46 C70 16 68 56 92 56 M132 36 C122 36 122 16 108 16 H86 C62 16 64 56 40 56",
	soundOutput:     "M0 36 H40 M40 26 H50 L64 14 V58 L50 46 H40 V26 M76 26 C84 31 84 41 76 46 M86 18 C99 27 99 45 86 54 M96 10 C114 23 114 49 96 62",
}

func pathIn(d string, r ui.Rect, w, h float32) *ui.Path {
	path := &ui.Path{}
	var op byte
	var in []float32
	var at, ctl ui.Point
	pt := func(i int) ui.Point { return ui.Point{X: r.X + in[i]*r.W/w, Y: r.Y + in[i+1]*r.H/h} }
	for _, f := range strings.Fields(d) {
		if f[0] >= 'A' && f[0] <= 'Z' {
			op, f, in = f[0], f[1:], in[:0]
		}
		v, _ := strconv.ParseFloat(f, 32)
		in = append(in, float32(v))
		need := map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4}[op]
		if len(in) < need {
			continue
		}
		switch op {
		case 'M':
			at = pt(0)
			path.MoveTo(at.X, at.Y)
		case 'L':
			at = pt(0)
			path.LineTo(at.X, at.Y)
		case 'H':
			at.X = r.X + in[0]*r.W/w
			path.LineTo(at.X, at.Y)
		case 'V':
			at.Y = r.Y + in[0]*r.H/h
			path.LineTo(at.X, at.Y)
		case 'C', 'S':
			first := ui.Point{X: 2*at.X - ctl.X, Y: 2*at.Y - ctl.Y}
			if op == 'C' {
				first = pt(0)
			}
			ctl, at = pt(need-4), pt(need-2)
			path.CubeTo(first.X, first.Y, ctl.X, ctl.Y, at.X, at.Y)
		}
		in = in[:0]
	}
	return path
}

func drawSoundNode(p *ui.Painter, r ui.Rect, n soundNode, color ui.Color) {
	p.StrokePath(pathIn(soundArts[n], r, 132, 72), 2.25, color)
	x := func(v float32) float32 { return r.X + v*r.W/132 }
	switch n {
	case soundNormalize:
		for i, h := range []float32{14, 42, 22, 54, 10, 28, 28, 28, 28, 28} {
			at := 18 + float32(i)*10
			if i >= 5 {
				at += 6
			}
			p.Fill(ui.Rect{X: x(at) - 3, Y: r.Y + (r.H-h)/2, W: 6, H: h}, color, 3)
		}
	case soundEffects:
		for _, at := range []ui.Point{{X: 34, Y: 50}, {X: 68, Y: 16}, {X: 100, Y: 40}} {
			p.Fill(ui.Rect{X: x(at.X) - 5, Y: r.Y + at.Y - 5, W: 10, H: 10}, color, 5)
		}
	}
}

func (a *app) soundChain(k *settingsKit) {
	if k.searching {
		return
	}
	c, ink, s := k.c, k.ink, &a.settings
	type node struct {
		id          soundNode
		name, value string
		desc        string
		live        bool
		control     func()
	}
	onOff := func(on bool) string { return pick2(on, "开", "关") }
	qVal := "默认"
	if q := a.qualityFor(accountSource); q != "" {
		for _, ql := range qualityLevels {
			if ql.level == q {
				qVal = qualityShort(ql.label)
				break
			}
		}
	}
	effectsVal := "关"
	if s.Effects.On {
		effectsVal = a.presetLabel()
	}
	transVal := "关"
	switch s.transition() {
	case transitionFade:
		transVal = "淡入淡出"
	case transitionSmart:
		transVal = "智能过渡"
	}
	outVal := "系统默认"
	if outs := a.outputs(); len(outs) > 0 {
		for _, o := range outs {
			if o.ID == s.OutputDevice {
				outVal = o.Name
				break
			}
		}
	}
	if s.Exclusive {
		outVal += " · 独占"
	}
	nodes := []node{
		{
			id: soundQuality, name: "音质", value: qVal,
			desc: "从音源获取音频流；不同音源可在下方各自选择默认播放音质",
			live: true,
		},
		{
			id: soundNormalize, name: "音量均衡", value: onOff(s.Normalize),
			desc: "按响度元数据自动平衡不同歌曲的音量差异",
			live: s.Normalize,
			control: func() {
				k.toggle("sc-normalize", "音量均衡", &s.Normalize, false, func() { a.pl.SetVolume(a.volume) })
			},
		},
		{
			id: soundEffects, name: "音效", value: effectsVal,
			desc: "应用均衡器、声场或响度等实时音频处理效果",
			live: s.Effects.On,
			control: func() {
				k.toggle("sc-effects", "音效", &s.Effects.On, false, a.effectsChanged)
			},
		},
		{
			id: soundTransition, name: "歌曲过渡", value: transVal,
			desc: "控制相邻曲目切换时的淡入淡出与智能混音衔接",
			live: s.transition() != transitionOff,
			control: func() {
				t := s.transition()
				if k.pick("sc-trans", "歌曲过渡", &t, "关闭", "淡入淡出", "智能过渡") {
					s.setTransition(t)
					a.changed()
				}
			},
		},
		{
			id: soundOutput, name: "输出设备", value: outVal,
			desc: "音频最终送达系统默认或指定输出设备（含 WASAPI 独占模式）",
			live: true,
		},
	}
	chosen := nodes[0]
	for _, n := range nodes {
		if int(n.id) == a.settingsView.soundNode {
			chosen = n
		}
	}
	k.lead("", func() {
		ui.Row(c.Key("sound-chain")).AlignItems(ui.Stretch).Children(func() {
			for i, n := range nodes {
				on := n.id == chosen.id
				b := ui.ButtonBase(c.Key(int(n.id))).Grow(1).Basis(0).MinWidth(0).Padding(14, 0, 12, 0).FocusRing(false).
					Label(n.name + "，" + n.value).Selected(on).Background(ui.Transparent).TextColor(ink.text)
				lit := b.AnimateTo("lit", pick2(on, float32(1), pick2(b.Hovered(), float32(0.4), 0)), motionHover)
				color := b.AnimateColor("line", pick2(n.live, a.previewAccent(c), ink.faint), motionHover)
				b.Draw(func(p *ui.Painter, r ui.Rect) {
					if lit < 0.01 {
						return
					}
					round := ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}
					if i > 0 {
						round.X, round.W = round.X-mainRadius, round.W+mainRadius
					}
					if i < len(nodes)-1 {
						round.W += mainRadius
					}
					clipTop(p, round, mainRadius, func() {
						p.Fill(r, ink.text.Alpha(pick2(a.pal.dark, float32(0.05), 0.07)*lit), 0)
					})
				})
				b.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
						ui.Box(c).Height(68).Draw(func(p *ui.Painter, r ui.Rect) { drawSoundNode(p, r, n.id, color) })
						ui.Text(c, n.name).FontSize(12).TextColor(ink.muted).TextAlign(ui.Center).SingleLine().Margin(6, 0, 0, 0)
						ui.Text(c, n.value).FontSize(13).FontWeight(600).TextAlign(ui.Center).SingleLine().Margin(1, 6, 0, 6)
					})
				})
				if b.Clicked() {
					a.settingsView.soundNode = int(n.id)
				}
			}
		})
		ui.Row(c.Key("sound-pane").Key(int(chosen.id))).MinHeight(48).Padding(10, 16).Gap(12).AlignItems(ui.Center).
			Draw(func(p *ui.Painter, r ui.Rect) { a.barFill(p, r, ink, barLast) }).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, chosen.name+" · "+chosen.value).FontSize(13.5).FontWeight(600).SingleLine()
				ui.Text(c, chosen.desc).FontSize(12).TextColor(ink.muted).SingleLine()
			})
			if chosen.control != nil {
				chosen.control()
			}
		})
	})
}
