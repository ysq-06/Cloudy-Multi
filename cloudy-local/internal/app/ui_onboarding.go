package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"netease-music-mygo/internal/furigana"
	"netease-music-mygo/internal/netproxy"
)

const onboardingSteps = 3

var (
	iconOnboardGlobe   = strokeIcon(`<circle cx="12" cy="12" r="9"/><path d="M3.6 9h16.8M3.6 15h16.8M12 3a13 13 0 0 1 0 18M12 3a13 13 0 0 0 0 18"/>`)
	iconOnboardMonitor = strokeIcon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`)
	iconOnboardShield  = strokeIcon(`<path d="M12 3l7 3v5c0 4.5-3 8.2-7 10-4-1.8-7-5.5-7-10V6l7-3z"/><path d="M9.5 12l1.8 1.8 3.4-3.6"/>`)
	iconOnboardSparkle = strokeIcon(`<path d="M12 3l1.6 4.8L18.5 9.5l-4.9 1.7L12 16l-1.6-4.8L5.5 9.5l4.9-1.7L12 3z"/><path d="M19 15l.7 2.1 2.1.7-2.1.7-.7 2.1-.7-2.1-2.1-.7 2.1-.7L19 15z"/>`)
	iconOnboardLayers  = strokeIcon(`<path d="M12 3l9 4.5-9 4.5-9-4.5L12 3z"/><path d="M3 12l9 4.5 9-4.5"/><path d="M3 16.5L12 21l9-4.5"/>`)
)

func (a *app) openOnboarding() {
	a.onboardingOpen = true
	a.onboardingStep = 0
	a.redraw()
}

func (a *app) finishOnboarding() {
	a.onboardingOpen = false
	a.settings.OnboardingDone = true
	a.changed()
}

// onboardingDialog renders the 3-step first-run setup guide with a branded
// hero header, interactive stepper, live status badges, theme preview cards,
// and prominent spoofed-GPU guidance (never forcing compatibility mode on).
func (a *app) onboardingDialog(c *ui.Context) {
	a.dialog(c, "onboarding", 0.34, &a.onboardingOpen, func(panel ui.Element) {
		ink := a.inkOn(false)
		dark := a.pal.dark
		w, h := c.Size()
		panel.Width(min(640, max(360, w-32))).MaxHeight(max(320, h-48)).TextColor(ink.text).Clip().Label("欢迎使用 Cloudy Multi")
		a.dialogPane(panel, 26, false)

		titles := [onboardingSteps]string{
			"欢迎使用 Cloudy Multi",
			"网络与显示设置",
			"外观与个性化",
		}
		subs := [onboardingSteps]string{
			"原生 GPU 渲染的多音源桌面音乐客户端，两分钟完成常用配置",
			"按需配置代理、IPv6 与显卡显示兼容性",
			"实时预览浅色与深色外观，调整后立即生效",
		}
		step := min(max(a.onboardingStep, 0), onboardingSteps-1)
		a.onboardingStep = step
		hasGpuWarn := a.settings.displayAutoDetail != ""

		panel.Children(func() {
			// Subtle accent-tinted hero header.
			a.onboardingHero(c, ink, dark, step, titles[step], subs[step])

			// Interactive 3-step progress bar.
			ui.Scroll(c.Key("onboarding-scroll")).Shrink(1).MinHeight(0).Padding(16, 28, 12, 28).Gap(16).Children(func() {
				a.onboardingStepper(c, ink, step, hasGpuWarn)
				switch step {
				case 0:
					a.onboardingSourcesStep(c, ink)
				case 1:
					a.onboardingNetworkDisplayStep(c, ink, dark)
				default:
					a.onboardingAppearanceStep(c, ink, dark)
				}
			})

			// Footer with subtle divider.
			line := ink.line.Alpha(0.6)
			ui.Row(c).Shrink(0).Padding(14, 28, 22, 28).Gap(10).AlignItems(ui.Center).
				Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X + 28, Y: r.Y, W: r.W - 56, H: 1}, line, 0)
				}).Children(func() {
				if step == 0 {
					if settingButton(c.Key("skip"), ink, "跳过引导", nil, false, false).Clicked() {
						a.finishOnboarding()
					}
				} else {
					ui.Text(c, "所有修改实时保存").FontSize(12).TextColor(ink.muted.Alpha(0.8))
				}
				ui.Box(c).Grow(1)
				if step > 0 {
					if settingButton(c.Key("prev"), ink, "上一步", nil, false, false).Clicked() {
						a.onboardingStep = step - 1
					}
				}
				if step < onboardingSteps-1 {
					if primaryButton(c.Key("next"), "下一步", nil, a.pal, false).Clicked() {
						a.onboardingStep = step + 1
					}
				} else {
					if primaryButton(c.Key("done"), "开始使用", nil, a.pal, false).Clicked() {
						a.finishOnboarding()
					}
				}
			})
		})
	})
}

func (a *app) onboardingHero(c *ui.Context, ink paneInk, dark bool, step int, title, sub string) {
	accent := a.pal.accent
	line := ink.line.Alpha(0.6)
	glow := accent.Alpha(0.14)
	if dark {
		glow = accent.Alpha(0.2)
	}
	ui.Row(c.Key("hero")).Shrink(0).Padding(22, 22, 18, 28).Gap(16).AlignItems(ui.Center).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{
				Angle: 135,
				Stops: []ui.GradientStop{
					{Color: glow, At: 0},
					{Color: accent.Alpha(0.03), At: 0.55},
					{Color: ui.Transparent, At: 1},
				},
			}, 0)
			p.Fill(ui.Rect{X: r.X + 28, Y: r.Y + r.H - 1, W: r.W - 56, H: 1}, line, 0)
		}).Children(func() {
		ui.Box(c).Size(52, 52).Radius(14).Shrink(0).Clip().
			Shadow(0, 6, 18, -4, accent.Alpha(0.32)).Children(func() {
			ui.Image(c, a.iconBitmap(a.settings.IconLook, dark)).Size(52, 52).Fit(ui.Cover)
		})
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				onboardingPill(c, fmt.Sprintf("第 %d / %d 步", step+1, onboardingSteps), accent.Alpha(0.14), accent)
				ui.Text(c, "v"+appMultiVersion).FontSize(11.5).FontFeatures("tnum").TextColor(ink.muted.Alpha(0.8))
			})
			ui.Text(c, title).FontSize(22).FontWeight(700).TextColor(ink.text)
			ui.Text(c, sub).FontSize(12.5).LineHeight(1.4).TextColor(ink.muted)
		})
		if iconButton(c.Key("dialog-close"), iconX, 16, ink.muted, "关闭").Clicked() {
			a.finishOnboarding()
		}
	})
}

func (a *app) onboardingStepper(c *ui.Context, ink paneInk, active int, gpuWarn bool) {
	labels := [onboardingSteps]string{"音源与账号", "网络与显示", "外观与体验"}
	dark := a.pal.dark
	surface := ink.hover.Alpha(0.45)
	if dark {
		surface = white.Alpha(0.05)
	}
	ui.Row(c.Key("stepper")).Padding(4, 4, 4, 4).Radius(14).Gap(4).
		Background(surface).Border(1, ink.line.Alpha(0.5)).Children(func() {
		for i, label := range labels {
			isActive := i == active
			isDone := i < active
			b := ui.ButtonBase(c.Key(i)).Grow(1).Basis(0).Height(34).PaddingX(10).Gap(8).
				Radius(8).AlignItems(ui.Center).Justify(ui.Center).FocusRing(false).Label(label)
			bg := ui.Transparent
			fg := ink.muted
			switch {
			case isActive:
				bg = white
				if dark {
					bg = white.Alpha(0.12)
				}
				fg = ink.text
			case b.Hovered():
				bg = ink.hover.Alpha(0.65)
				fg = ink.text
			}
			if isActive {
				b.Background(bg).Border(1, ink.line.Alpha(0.75)).Shadow(0, 1, 4, 0, ui.RGBA(0, 0, 0, 0.08))
			} else {
				b.Background(b.AnimateColor("bg", bg, motionHover))
			}
			if b.Clicked() {
				a.onboardingStep = i
			}
			b.Children(func() {
				badgeBg := ink.muted.Alpha(0.18)
				badgeFg := ink.muted
				switch {
				case isActive:
					badgeBg, badgeFg = a.pal.accent, a.pal.onAccent
				case isDone:
					badgeBg, badgeFg = a.pal.accent.Alpha(0.18), a.pal.accent
				case i == 1 && gpuWarn:
					badgeBg, badgeFg = warnColor.Alpha(0.22), warnColor
				}
				ui.Box(c).Size(18, 18).Radius(999).Center().Shrink(0).Background(badgeBg).Children(func() {
					if isDone {
						ui.Icon(c, iconCheck).Size(11, 11).TextColor(badgeFg)
					} else {
						ui.Text(c, fmt.Sprintf("%d", i+1)).FontSize(10.5).FontWeight(700).FontFeatures("tnum").TextColor(badgeFg)
					}
				})
				weight := 500
				if isActive {
					weight = 600
				}
				ui.Text(c, label).FontSize(12.5).FontWeight(weight).TextColor(fg).SingleLine()
				if i == 1 && gpuWarn && !isActive {
					ui.Box(c).Size(6, 6).Radius(999).Shrink(0).Background(warnColor)
				}
			})
		}
	})
}

func onboardingPill(c *ui.Context, text string, bg, fg ui.Color) {
	ui.Box(c).Height(20).PaddingX(8).Radius(999).Center().Shrink(0).Background(bg).Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(fg).SingleLine()
	})
}

func (a *app) onboardingSurface(dark bool, ink paneInk) (bg, border ui.Color) {
	if dark {
		return white.Alpha(0.055), white.Alpha(0.09)
	}
	return ink.hover.Alpha(0.45), ink.line.Alpha(0.65)
}

func (a *app) onboardingIconBadge(c *ui.Context, icon *ui.SVG, bg, fg ui.Color, size float32) {
	ui.Box(c).Size(size, size).Radius(8).Center().Shrink(0).Background(bg).Children(func() {
		ui.Icon(c, icon).Size(size*0.5, size*0.5).TextColor(fg)
	})
}

func (a *app) onboardingFeature(c *ui.Context, ink paneInk, dark bool, key string, icon *ui.SVG, title, desc string) {
	bg, border := a.onboardingSurface(dark, ink)
	ui.Column(c.Key(key)).Grow(1).Basis(0).Padding(13, 14).Radius(14).Gap(8).
		Background(bg).Border(1, border).Children(func() {
		a.onboardingIconBadge(c, icon, a.pal.accent.Alpha(0.14), a.pal.accent, 30)
		ui.Column(c).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(13.5).FontWeight(600).TextColor(ink.text).SingleLine()
			ui.Text(c, desc).FontSize(11.5).LineHeight(1.4).TextColor(ink.muted)
		})
	})
}

func (a *app) onboardingActionCard(c *ui.Context, ink paneInk, dark bool, key string, icon *ui.SVG, title, pillText string, pillBg, pillFg ui.Color, desc, action string, onClick func()) {
	bg, border := a.onboardingSurface(dark, ink)
	ui.Row(c.Key(key)).Padding(14, 16).Radius(14).Gap(14).AlignItems(ui.Center).
		Background(bg).Border(1, border).Children(func() {
		a.onboardingIconBadge(c, icon, a.pal.accent.Alpha(0.12), a.pal.accent, 38)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(ink.text).SingleLine()
				if pillText != "" {
					onboardingPill(c, pillText, pillBg, pillFg)
				}
			})
			ui.Text(c, desc).FontSize(12.5).LineHeight(1.42).TextColor(ink.muted)
		})
		if action != "" && onClick != nil {
			if settingButton(c.Key("act"), ink, action, nil, false, false).Clicked() {
				onClick()
			}
		}
	})
}

func (a *app) onboardingSourcesStep(c *ui.Context, ink paneInk) {
	dark := a.pal.dark
	// 3-column capability strip.
	ui.Row(c.Key("features")).Gap(10).AlignItems(ui.Stretch).Children(func() {
		a.onboardingFeature(c, ink, dark, "multi", iconOnboardLayers, "多音源聚合", "独立插件扩展网易云、QQ 与洛雪脚本")
		a.onboardingFeature(c, ink, dark, "gpu", iconOnboardSparkle, "原生 GPU 渲染", "液态玻璃与零拷贝动态壁纸")
		a.onboardingFeature(c, ink, dark, "lite", iconZap, "轻量低内存", "无指针 mmap 词典，后台自动释放")
	})

	pluginIDs := make(map[string]struct{}, len(a.plugins.installed))
	for id := range a.plugins.installed {
		pluginIDs[id] = struct{}{}
	}
	if a.v12Plugins != nil {
		for _, info := range a.v12Plugins.List() {
			if info.Manifest.ID != "" {
				pluginIDs[info.Manifest.ID] = struct{}{}
			}
		}
	}
	pluginCount := len(pluginIDs)
	pluginPill, pluginPillBg, pluginPillFg := "按需安装", ink.hover.Alpha(0.9), ink.muted
	if pluginCount > 0 {
		pluginPill = fmt.Sprintf("已装 %d 个", pluginCount)
		pluginPillBg, pluginPillFg = a.pal.accent.Alpha(0.14), a.pal.accent
	}
	a.onboardingActionCard(
		c, ink, dark, "plugins", iconOnboardLayers,
		"配置音源插件", pluginPill, pluginPillBg, pluginPillFg,
		"通过独立插件接入各平台音源、洛雪脚本与动态壁纸扩展。",
		"打开插件",
		func() {
			a.finishOnboarding()
			a.openSettingsAt(settingsPlugins)
		},
	)

	acctPill, acctPillBg, acctPillFg := "可选", ink.hover.Alpha(0.9), ink.muted
	acctDesc := "未登录也可播本地与聚合内容；登录后同步日推、歌单与云盘。"
	acctBtn := "去登录"
	if a.profile != nil || a.qqLoggedInState() {
		acctPill = "已登录"
		acctPillBg, acctPillFg = a.pal.accent.Alpha(0.14), a.pal.accent
		acctDesc = "当前账号已就绪，歌单与每日推荐将自动同步。"
		acctBtn = "管理账号"
	}
	a.onboardingActionCard(
		c, ink, dark, "account", iconUser,
		"登录音乐账号", acctPill, acctPillBg, acctPillFg,
		acctDesc, acctBtn,
		func() {
			a.finishOnboarding()
			a.openLogin()
		},
	)

	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 2, 0, 2).Children(func() {
		ui.Icon(c, iconInfo).Size(13, 13).Shrink(0).TextColor(ink.muted.Alpha(0.75))
		ui.Text(c, "稍后随时可在「设置 → 关于 → 新手引导」重新打开本向导。").
			FontSize(12).TextColor(ink.muted.Alpha(0.85))
	})
}

func (a *app) onboardingNetworkDisplayStep(c *ui.Context, ink paneInk, dark bool) {
	s := &a.settings
	bg, border := a.onboardingSurface(dark, ink)
	divider := ink.line.Alpha(0.55)

	proxyLabels := []string{"跟随系统", "直连"}
	proxyIdx := 0
	proxyDesc := "当前使用系统代理；如需自定义地址可前往「设置 → 系统」"
	if netproxy.NormalizeMode(s.ProxyMode) == netproxy.ModeDirect {
		proxyIdx = 1
		proxyDesc = "当前直接连接音源服务器；如请求超时可切回跟随系统"
	}

	ui.Column(c.Key("net-group")).Gap(6).Children(func() {
		ui.Text(c, "网络连接").FontSize(12).FontWeight(600).TextColor(ink.muted).Padding(0, 4, 0, 4)
		ui.Column(c.Key("net-card")).Radius(14).Background(bg).Border(1, border).Children(func() {
			ui.Row(c.Key("proxy-row")).Padding(13, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				a.onboardingIconBadge(c, iconOnboardGlobe, a.pal.accent.Alpha(0.12), a.pal.accent, 32)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "代理模式").FontSize(14).FontWeight(600).TextColor(ink.text)
					ui.Text(c, proxyDesc).FontSize(12).LineHeight(1.35).TextColor(ink.muted)
				})
				a.segmentedControl(c.Key("ob-proxy"), &proxyIdx, proxyLabels, true, func(i int) {
					if i == 1 {
						s.ProxyMode = netproxy.ModeDirect
					} else {
						s.ProxyMode = netproxy.ModeSystem
					}
					_ = netproxy.Apply(s.ProxyMode, s.ProxyURL)
					a.changed()
				})
			})
			ui.Row(c.Key("ipv6-row")).Padding(13, 16).AlignItems(ui.Center).Gap(12).
				Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X + 16, Y: r.Y, W: r.W - 32, H: 1}, divider, 0)
				}).Children(func() {
				a.onboardingIconBadge(c, iconOnboardShield, a.pal.accent.Alpha(0.12), a.pal.accent, 32)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "启用 IPv6").FontSize(14).FontWeight(600).TextColor(ink.text)
					ui.Text(c, "默认关闭（仅走 IPv4），避免无公网 IPv6 网络出现超时").FontSize(12).LineHeight(1.35).TextColor(ink.muted)
				})
				if settingSwitch(c.Key("ob-ipv6"), &s.EnableIPv6).Label("启用 IPv6").Changed() {
					netproxy.SetIPv6(s.EnableIPv6)
					a.changed()
				}
			})
		})
	})

	ad := s.displayAdapter
	ui.Column(c.Key("gpu-group")).Gap(6).Children(func() {
		ui.Text(c, "显卡与显示兼容性").FontSize(12).FontWeight(600).TextColor(ink.muted).Padding(0, 4, 0, 4)
		if s.displayAutoDetail != "" {
			// Prominent big-text recommendation without forcing compatibility mode on.
			ui.Column(c.Key("gpu-warn")).Padding(15, 16).Radius(14).Gap(10).
				Background(warnColor.Alpha(0.12)).Border(1, warnColor.Alpha(0.48)).Children(func() {
				ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
					a.onboardingIconBadge(c, iconWarn, warnColor.Alpha(0.2), warnColor, 34)
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, "如出现花屏、闪屏或重影，请切换到显示兼容模式").
							FontSize(17.5).FontWeight(700).LineHeight(1.35).TextColor(ink.text)
						ui.Text(c, "检测到显卡名称与硬件标识不一致，当前未强制开启兼容模式；切换后仅禁用桌面透出材质，应用内液态玻璃与视频/图片壁纸仍可用。").
							FontSize(12.5).LineHeight(1.42).TextColor(ink.muted)
					})
				})
				if ad.Description != "" || ad.VendorID != 0 {
					ui.Box(c).Padding(6, 10).Radius(8).
						Background(warnColor.Alpha(0.1)).Children(func() {
						ui.Text(c, "检测到："+formatAdapterSummary(ad)).
							FontSize(11).LineHeight(1.38).FontFeatures("tnum").TextColor(ink.text.Alpha(0.9))
					})
				}
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "未强制开启兼容模式，可按需一键切换并重启").
						FontSize(12).TextColor(ink.muted.Alpha(0.9)).Grow(1).Shrink(1).MinWidth(0)
					if settingButton(c.Key("ob-compat-restart"), ink, "切换并重启", nil, false, false).Clicked() {
						a.onboardingOpen = false
						s.OnboardingDone = true
						setBoolPtr(&s.DisplayCompat, true)
						_ = s.save()
						relaunchApp()
					}
				})
			})
		} else {
			gpuSummary := "未检测到异常显卡标识；如未来出现花屏、闪屏或重影，可在「设置 → 外观」开启兼容模式。"
			if ad.Description != "" || ad.VendorID != 0 {
				gpuSummary = formatAdapterSummary(ad) + "。如出现花屏或重影，可在「设置 → 外观」开启兼容模式（保留液态玻璃与壁纸）。"
			}
			okFg := ui.RGB(42, 168, 104)
			if dark {
				okFg = ui.RGB(88, 214, 148)
			}
			ui.Row(c.Key("gpu-ok")).Padding(14, 16).Radius(14).Gap(12).AlignItems(ui.Center).
				Background(bg).Border(1, border).Children(func() {
				a.onboardingIconBadge(c, iconOnboardMonitor, okFg.Alpha(0.14), okFg, 34)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "显示兼容模式").FontSize(14).FontWeight(600).TextColor(ink.text).SingleLine()
						onboardingPill(c, "默认关闭 · 无需介入", okFg.Alpha(0.14), okFg)
					})
					ui.Text(c, gpuSummary).FontSize(12).LineHeight(1.4).TextColor(ink.muted)
				})
			})
		}
	})
}

func (a *app) onboardingAppearanceStep(c *ui.Context, ink paneInk, dark bool) {
	s := &a.settings
	bg, border := a.onboardingSurface(dark, ink)
	divider := ink.line.Alpha(0.55)

	// Visual theme preview cards.
	ui.Column(c.Key("theme-group")).Gap(6).Children(func() {
		ui.Text(c, "选择外观主题").FontSize(12).FontWeight(600).TextColor(ink.muted).Padding(0, 4, 0, 4)
		ui.Row(c.Key("theme-cards")).Gap(10).AlignItems(ui.Stretch).Children(func() {
			themes := []struct {
				mode, label, hint string
			}{
				{"system", "跟随系统", "自动随 Windows 切换"},
				{"light", "浅色", "明亮通透"},
				{"dark", "深色", "护眼沉浸"},
			}
			for _, th := range themes {
				selected := s.Appearance == th.mode || (s.Appearance == "" && th.mode == "system")
				a.onboardingThemeCard(c, ink, dark, th.mode, th.label, th.hint, selected, func() {
					s.Appearance = th.mode
					a.changed()
				})
			}
		})
	})

	// Experience toggles.
	ui.Column(c.Key("exp-group")).Gap(6).Children(func() {
		ui.Text(c, "质感与歌词").FontSize(12).FontWeight(600).TextColor(ink.muted).Padding(0, 4, 0, 4)
		ui.Column(c.Key("exp-card")).Radius(14).Background(bg).Border(1, border).Children(func() {
			ui.Row(c.Key("glass-row")).Padding(13, 16).AlignItems(ui.Center).Gap(12).Children(func() {
				a.onboardingIconBadge(c, iconOnboardSparkle, a.pal.accent.Alpha(0.12), a.pal.accent, 32)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "液态玻璃播放栏").FontSize(14).FontWeight(600).TextColor(ink.text)
					ui.Text(c, "启用悬浮玻璃胶囊播放栏，可随时在「设置 → 外观」精细调整").FontSize(12).LineHeight(1.35).TextColor(ink.muted)
				})
				if settingSwitch(c.Key("ob-glass"), &s.LiquidGlass).Label("液态玻璃播放栏").Changed() {
					a.changed()
				}
			})
			ui.Row(c.Key("furi-row")).Padding(13, 16).AlignItems(ui.Center).Gap(12).
				Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(ui.Rect{X: r.X + 16, Y: r.Y, W: r.W - 32, H: 1}, divider, 0)
				}).Children(func() {
				a.onboardingIconBadge(c, iconLyrics, a.pal.accent.Alpha(0.12), a.pal.accent, 32)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, "日语歌词汉字注音（假名）").FontSize(14).FontWeight(600).TextColor(ink.text)
					ui.Text(c, "按需加载无指针 mmap 词典缓存，关闭时零常驻堆占用").FontSize(12).LineHeight(1.35).TextColor(ink.muted)
				})
				if settingSwitch(c.Key("ob-furigana"), &s.LyricFurigana).Label("日语歌词汉字注音（假名）").Changed() {
					if !s.LyricFurigana {
						furigana.Unload()
						clear(a.furiganaCache)
						a.releaseSoon()
					}
					a.changed()
				}
			})
		})
	})

	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 2, 0, 2).Children(func() {
		ui.Icon(c, iconInfo).Size(13, 13).Shrink(0).TextColor(a.pal.accent)
		ui.Text(c, "随时可在「设置 → 关于 → 新手引导」重新打开本向导。").
			FontSize(12).TextColor(ink.muted.Alpha(0.88))
	})
}

func (a *app) onboardingThemeCard(c *ui.Context, ink paneInk, dark bool, mode, label, hint string, selected bool, onSelect func()) {
	bg, border := a.onboardingSurface(dark, ink)
	borderW := float32(1)
	b := ui.ButtonBase(c.Key("theme-"+mode)).Grow(1).Basis(0).Padding(10, 10, 11, 10).Radius(14).Gap(9).
		FocusRing(false).Label(label)
	if selected {
		bg = a.pal.accent.Alpha(0.09)
		border = a.pal.accent
		borderW = 1.5
	} else if b.Hovered() {
		bg = ink.hover.Alpha(0.75)
	}
	b.Background(b.AnimateColor("bg", bg, motionHover)).Border(borderW, border)
	if b.Clicked() && onSelect != nil {
		onSelect()
	}
	accent := a.pal.accent
	b.Column().AlignItems(ui.Stretch).Children(func() {
		// Miniature player window mockup drawn directly on canvas.
		ui.Box(c).AlignSelf(ui.Stretch).Height(74).Radius(8).Clip().Draw(func(p *ui.Painter, r ui.Rect) {
			drawMiniTheme := func(clip ui.Rect, isDark bool) {
				p.Clip(clip, 0, func() {
					winBg := ui.RGB(246, 246, 249)
					sideBg := ui.RGB(233, 234, 239)
					cardBg := ui.RGB(255, 255, 255)
					barBg := ui.RGBA(255, 255, 255, 0.92)
					lineInk := ui.RGBA(28, 28, 34, 0.24)
					if isDark {
						winBg = ui.RGB(22, 22, 26)
						sideBg = ui.RGB(31, 31, 37)
						cardBg = ui.RGB(44, 44, 52)
						barBg = ui.RGBA(38, 38, 46, 0.94)
						lineInk = ui.RGBA(240, 240, 246, 0.28)
					}
					p.Fill(r, winBg, 8)
					sideW := r.W * 0.27
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: sideW, H: r.H}, sideBg, 0)
					// Sidebar items.
					p.Fill(ui.Rect{X: r.X + 7, Y: r.Y + 11, W: sideW - 14, H: 6}, accent.Alpha(0.85), 3)
					p.Fill(ui.Rect{X: r.X + 7, Y: r.Y + 22, W: sideW - 18, H: 4}, lineInk, 2)
					p.Fill(ui.Rect{X: r.X + 7, Y: r.Y + 31, W: sideW - 16, H: 4}, lineInk, 2)
					p.Fill(ui.Rect{X: r.X + 7, Y: r.Y + 40, W: sideW - 20, H: 4}, lineInk, 2)
					// Main miniature album cards.
					cx := r.X + sideW + 9
					cw := (r.W - sideW - 24) / 2
					p.Fill(ui.Rect{X: cx, Y: r.Y + 11, W: cw, H: 32}, cardBg, 5)
					p.Fill(ui.Rect{X: cx + cw + 6, Y: r.Y + 11, W: cw, H: 32}, cardBg, 5)
					p.Fill(ui.Rect{X: cx + 5, Y: r.Y + 16, W: cw - 10, H: 14}, accent.Alpha(0.42), 3)
					p.Fill(ui.Rect{X: cx + 5, Y: r.Y + 34, W: cw * 0.65, H: 3.5}, lineInk, 2)
					p.Fill(ui.Rect{X: cx + cw + 11, Y: r.Y + 16, W: cw - 10, H: 14}, ui.RGBA(92, 132, 232, 0.36), 3)
					p.Fill(ui.Rect{X: cx + cw + 11, Y: r.Y + 34, W: cw * 0.58, H: 3.5}, lineInk, 2)
					// Floating glass player capsule at bottom.
					p.Fill(ui.Rect{X: cx - 2, Y: r.Y + r.H - 20, W: r.W - sideW - 14, H: 13}, barBg, 6.5)
					p.Fill(ui.Rect{X: cx + 2, Y: r.Y + r.H - 17, W: 7, H: 7}, accent, 2.5)
					p.Fill(ui.Rect{X: cx + 13, Y: r.Y + r.H - 14.5, W: (r.W - sideW - 44) * 0.68, H: 2.5}, lineInk, 1.25)
				})
			}
			p.Clip(r, 8, func() {
				if mode == "system" {
					half := r.W / 2
					drawMiniTheme(ui.Rect{X: r.X, Y: r.Y, W: half, H: r.H}, false)
					drawMiniTheme(ui.Rect{X: r.X + half, Y: r.Y, W: r.W - half, H: r.H}, true)
					p.Fill(ui.Rect{X: r.X + half - 0.5, Y: r.Y, W: 1, H: r.H}, ink.line.Alpha(0.55), 0)
				} else {
					drawMiniTheme(r, mode == "dark")
				}
			})
			p.Stroke(r, ink.line.Alpha(0.55), 8, 1)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(ink.text).SingleLine()
				ui.Text(c, hint).FontSize(11).TextColor(ink.muted).SingleLine()
			})
			if selected {
				ui.Box(c).Size(18, 18).Radius(999).Center().Shrink(0).Background(a.pal.accent).Children(func() {
					ui.Icon(c, iconCheck).Size(11, 11).TextColor(a.pal.onAccent)
				})
			} else {
				ui.Box(c).Size(18, 18).Radius(999).Shrink(0).Border(1, ink.line.Alpha(0.8))
			}
		})
	})
}
