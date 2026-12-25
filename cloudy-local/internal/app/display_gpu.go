package app

import (
	"fmt"
	"slices"
	"strings"
)

const (
	pciVendorNVIDIA uint32 = 0x10de
	pciVendorAMD    uint32 = 0x1002
	pciVendorIntel  uint32 = 0x8086
	pciVendorMSFT   uint32 = 0x1414
)

type displayAdapterInfo struct {
	Description          string
	VendorID             uint32
	DeviceID             uint32
	SubSysID             uint32
	Revision             uint32
	DedicatedVideoMemory uint64
}

// knownGPUName maps common PCI (VendorID, DeviceID) pairs to approximate
// marketing names for diagnostics when driver strings are spoofed.
func knownGPUName(vendorID, deviceID uint32) string {
	switch vendorID {
	case pciVendorNVIDIA:
		switch deviceID {
		// Blackwell (RTX 50)
		case 0x2b85:
			return "GeForce RTX 5090"
		case 0x2b87:
			return "GeForce RTX 5090 D"
		case 0x2c02:
			return "GeForce RTX 5080"
		case 0x2c05:
			return "GeForce RTX 5070 Ti"
		case 0x2f04:
			return "GeForce RTX 5070"
		case 0x2d04:
			return "GeForce RTX 5060 Ti"
		case 0x2d05:
			return "GeForce RTX 5060"
		// Ada (RTX 40)
		case 0x2684:
			return "GeForce RTX 4090"
		case 0x2702:
			return "GeForce RTX 4080 Super"
		case 0x2704:
			return "GeForce RTX 4080"
		case 0x2705:
			return "GeForce RTX 4070 Ti Super"
		case 0x2782:
			return "GeForce RTX 4070 Ti"
		case 0x2783:
			return "GeForce RTX 4070 Super"
		case 0x2786:
			return "GeForce RTX 4070"
		case 0x2803, 0x2805:
			return "GeForce RTX 4060 Ti"
		case 0x2882:
			return "GeForce RTX 4060"
		// Ampere (RTX 30)
		case 0x2204:
			return "GeForce RTX 3090"
		case 0x2206, 0x2216:
			return "GeForce RTX 3080"
		case 0x2484, 0x2488:
			return "GeForce RTX 3070"
		case 0x2489, 0x24c9:
			return "GeForce RTX 3060 Ti"
		case 0x2503, 0x2504:
			return "GeForce RTX 3060"
		case 0x2507, 0x2582:
			return "GeForce RTX 3050"
		// Turing / Pascal / Maxwell
		case 0x1e07:
			return "GeForce RTX 2080 Ti"
		case 0x1f08:
			return "GeForce RTX 2060"
		case 0x2182:
			return "GeForce GTX 1660 Ti"
		case 0x2184, 0x21c4:
			return "GeForce GTX 1660"
		case 0x1b06:
			return "GeForce GTX 1080 Ti"
		case 0x1b80:
			return "GeForce GTX 1080"
		case 0x1b81:
			return "GeForce GTX 1070"
		case 0x1c03:
			return "GeForce GTX 1060 6GB"
		case 0x1c82:
			return "GeForce GTX 1050 Ti"
		case 0x1380:
			return "GeForce GTX 750 Ti"
		}
	case pciVendorAMD:
		switch deviceID {
		case 0x7550:
			return "Radeon RX 9070 / 9070 XT"
		case 0x744c:
			return "Radeon RX 7900 XT / XTX"
		case 0x747e:
			return "Radeon RX 7800 XT / 7700 XT"
		case 0x7480:
			return "Radeon RX 7600"
		case 0x73bf:
			return "Radeon RX 6900 XT / 6800 XT"
		case 0x73df:
			return "Radeon RX 6700 XT / 6750 XT"
		case 0x73ff:
			return "Radeon RX 6600 / 6600 XT"
		case 0x731f:
			return "Radeon RX 5700 / 5700 XT"
		case 0x67df:
			return "Radeon RX 470 / 480 / 570 / 580"
		}
	case pciVendorIntel:
		switch deviceID {
		case 0x56a0:
			return "Intel Arc A770"
		case 0x56a1:
			return "Intel Arc A750"
		case 0x56a5:
			return "Intel Arc A380"
		case 0xe20b:
			return "Intel Arc B580"
		case 0xe20c:
			return "Intel Arc B570"
		}
	}
	return ""
}

func formatAdapterSummary(info displayAdapterInfo) string {
	base := fmt.Sprintf("%s（0x%04x / 0x%04x）", info.Description, info.VendorID, info.DeviceID)
	var extra []string
	if real := knownGPUName(info.VendorID, info.DeviceID); real != "" && !adapterMatchesKnownName(info.Description, real) {
		extra = append(extra, "PCI ID 对应 "+real)
	}
	if info.DedicatedVideoMemory >= 1<<28 {
		extra = append(extra, fmt.Sprintf("显存 %.1f GB", float64(info.DedicatedVideoMemory)/(1<<30)))
	}
	if len(extra) == 0 {
		return base
	}
	return base + " · " + strings.Join(extra, " · ")
}

func adapterMatchesKnownName(desc, known string) bool {
	d := strings.ToLower(desc)
	k := strings.ToLower(known)
	k = strings.TrimPrefix(k, "geforce ")
	k = strings.TrimPrefix(k, "radeon ")
	k = strings.TrimPrefix(k, "intel ")
	parts := strings.Split(k, "/")
	prefix := ""
	for i, part := range parts {
		p := strings.TrimSpace(part)
		if i == 0 {
			if idx := strings.IndexByte(p, ' '); idx > 0 {
				prefix = p[:idx+1]
			}
		} else if prefix != "" && !strings.HasPrefix(p, prefix) {
			p = prefix + p
		}
		if p != "" && strings.Contains(d, p) {
			return true
		}
	}
	return false
}

// inspectPrimaryAdapter reads the primary DXGI adapter. Tests override it.
var inspectPrimaryAdapter = queryPrimaryAdapter

func adapterTokens(desc string) []string {
	return strings.FieldsFunc(strings.ToLower(desc), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func isFourDigitStartingWith(tok string, prefixes string) bool {
	if len(tok) != 4 || !strings.ContainsRune(prefixes, rune(tok[0])) {
		return false
	}
	for i := 1; i < 4; i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return false
		}
	}
	return true
}

func isIntelArcModel(tok string) bool {
	if len(tok) != 4 || (tok[0] != 'a' && tok[0] != 'b') {
		return false
	}
	for i := 1; i < 4; i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return false
		}
	}
	return true
}

func hasTokenPair(tokens []string, first string, matchSecond func(string) bool) bool {
	for i := 0; i+1 < len(tokens); i++ {
		if tokens[i] == first && matchSecond(tokens[i+1]) {
			return true
		}
	}
	return false
}

func claimedAdapterVendors(tokens []string) []uint32 {
	var vendors []uint32
	add := func(v uint32) {
		if !slices.Contains(vendors, v) {
			vendors = append(vendors, v)
		}
	}
	has := func(w string) bool { return slices.Contains(tokens, w) }

	if has("nvidia") || has("geforce") || has("quadro") || has("rtx") || has("gtx") || has("titan") {
		add(pciVendorNVIDIA)
	}
	if has("amd") || has("radeon") || has("firepro") || has("ati") {
		add(pciVendorAMD)
	}
	if has("intel") || has("iris") || has("uhd") ||
		(has("hd") && has("graphics")) ||
		(has("arc") && (has("intel") || has("graphics") || slices.ContainsFunc(tokens, isIntelArcModel))) {
		add(pciVendorIntel)
	}
	return vendors
}

// detectSpoofedAdapter reports physically impossible mismatches between the
// DXGI adapter's PCI IDs and its reported description string. It uses only
// hard contradictions (cross-vendor names, multi-vendor names, zero vendor ID,
// and impossible same-vendor generation claims) to avoid false positives.
func detectSpoofedAdapter(info displayAdapterInfo) (string, bool) {
	desc := strings.TrimSpace(info.Description)
	if (info.VendorID == 0 && desc == "") || info.VendorID == pciVendorMSFT {
		return "", false
	}
	tokens := adapterTokens(desc)
	claimed := claimedAdapterVendors(tokens)

	if len(claimed) > 1 {
		return "multi-vendor-name", true
	}
	if info.VendorID == 0 && desc != "" {
		return "zero-vendor-id", true
	}
	if len(claimed) == 1 && claimed[0] != info.VendorID {
		return "vendor-name-mismatch", true
	}

	has := func(w string) bool { return slices.Contains(tokens, w) }
	if info.VendorID == pciVendorNVIDIA && info.DeviceID != 0 {
		// Ampere (RTX 30), Ada (RTX 40), and Blackwell (RTX 50) have no GTX/GT SKUs.
		if info.DeviceID >= 0x2200 && (has("gtx") || has("gt")) {
			return "nvidia-rtx-silicon-named-gtx", true
		}
		// Pre-Turing (Kepler/Maxwell/Pascal) has no RTX SKUs.
		if info.DeviceID < 0x1e00 && has("rtx") {
			return "nvidia-pre-rtx-named-rtx", true
		}
		// Budget legacy NVIDIA SKUs never ship with >= 10 GiB dedicated VRAM.
		if info.DedicatedVideoMemory >= 10<<30 && (has("750") || has("950") || has("960") || has("1050") || has("1060")) {
			return "nvidia-vram-mismatch", true
		}
	}
	if info.VendorID == pciVendorAMD && info.DeviceID != 0 {
		// RDNA 1/2/3/4 silicon cannot legitimately report legacy HD 5xxx-7xxx or R7/R9 names.
		if info.DeviceID >= 0x7300 && (has("r7") || has("r9") || hasTokenPair(tokens, "hd", func(s string) bool {
			return isFourDigitStartingWith(s, "567")
		})) {
			return "amd-rdna-named-legacy", true
		}
		// Pre-Polaris silicon cannot legitimately report modern RX 6xxx/7xxx/9xxx names.
		if info.DeviceID < 0x67df && hasTokenPair(tokens, "rx", func(s string) bool {
			return isFourDigitStartingWith(s, "679")
		}) {
			return "amd-legacy-named-modern", true
		}
	}
	return "", false
}
