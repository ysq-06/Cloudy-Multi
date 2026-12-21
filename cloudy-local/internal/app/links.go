package app

import "github.com/egoist/mygo"

// Where listeners reach the app's author and its installers, besides
// GitHub, which many of their networks cannot reach.

// updateMirrors are the prefixes the updater fetches a release on GitHub
// through when GitHub does not answer: public GitHub proxies, measured
// reachable from China. The updates are verified with the app's key
// whatever they come through, so a proxy only carries the bytes.
var updateMirrors = []string{
	"https://gh-proxy.com/",
	"https://ghfast.top/",
}

// updateMirrorRewrites map Cloudy Multi's GitHub release URLs directly to the
// official Gitee mirror repository (tried before public GitHub proxies). All
// manifests, archives, and deltas remain verified against the Ed25519 key.
var updateMirrorRewrites = []mygo.URLRewrite{
	{
		From: "https://github.com/ysq-06/Cloudy-Multi/releases/latest/download/",
		To:   "https://gitee.com/shuoqi628/cloudy-multi-updates/releases/download/updates/",
	},
	{
		From: "https://github.com/ysq-06/Cloudy-Multi/releases/download/",
		To:   "https://gitee.com/shuoqi628/cloudy-multi-updates/releases/download/",
	},
}

// manualDownloadURL is the cloud drive share of the installers, offered
// when an update cannot be fetched at all: the author's Quark folder, which
// each release's installers are put in, the link and its code the same.
var manualDownloadURL = "https://pan.quark.cn/s/526f0ba41c31?pwd=8FuH"

// feedbackBilibiliUID is the author's Bilibili account, whose private
// messages feedback goes to.
var feedbackBilibiliUID int64 = 353816056
