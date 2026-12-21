package plugin

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxSceneProperties = 256
	maxPropertyOptions = 64
)

var (
	weAudioPropertyHintRe  = regexp.MustCompile(`(?i)(?:\bvolume\b|\bmute(?:d)?\b|\bsilent\b|\baudio\s*(?:volume|level|gain|enable|enabled|toggle)\b|\bmusic\s*(?:volume|level|gain|size|enable|enabled|toggle)\b|\bsound\s*(?:volume|level|gain|enable|enabled|toggle)\b|音量|静音|无声|音乐(?:大小|音量|开关)|声音(?:大小|音量|开关)|音效(?:大小|音量|开关))`)
	weAudioPropertyKeyRe   = regexp.MustCompile(`(?i)^(?:volume|dbvolume|musicvolume|music_volume|audiovolume|audio_volume|soundvolume|sound_volume|bgmvolume|bgm_volume|muteaudio|audiomute|mutemusic|musicmute|music|audio|sound|bgm)$`)
	weAudioStandaloneRe    = regexp.MustCompile(`(?i)^(?:(?:background\s*(?:audio|music|sound)|背景(?:音频|音乐|声音))|(?:audio|music|sound|bgm|音频|音乐|声音)(?:[\s,，、/_-]*(?:audio|music|sound|bgm|音频|音乐|声音|\d+))*)$`)
	weAudioVisualHintRe    = regexp.MustCompile(`(?i)(?:visuali[sz](?:er|ation)|\bbars?\b|\bring\b|\bpulse\b|\bthreshold\b|\bsensitiv(?:e|ity)\b|\bintensity\b|\bcolou?r\b|\bopacity\b|\btransparen(?:cy|t)\b|\bbounce\b|\bflicker\b|\balbum\b|\binformation\b|\bresponse\b|\breactive\b|\bfrequency\b|\bspectrum\b|\bwave\b|\bnote\b|可视|频谱|跳动|闪烁|响应|颜色|透明|专辑|封面|信息|轨迹)`)
	weAudioDecibelHintRe   = regexp.MustCompile(`(?i)(?:\bdb\b|decibel|分贝)`)
	weAudioOffOptionHintRe = regexp.MustCompile(`(?i)(?:\bnone\b|\boff\b|\bmute(?:d)?\b|\bsilent\b|\bdisable(?:d)?\b|关闭|静音|无声|不要音乐|无音乐)`)
	weMutePropertyHintRe   = regexp.MustCompile(`(?i)(?:\bmute(?:d)?\b|\bsilent\b|静音|无声)`)
	weSafePropertyKeyRe    = regexp.MustCompile(`(?i)^[a-z0-9_.-]{1,128}$`)
	weHTMLTagRe            = regexp.MustCompile(`<[^>]{0,512}>`)
	weWorkshopDigitsRe     = regexp.MustCompile(`^\d{5,32}$`)
	weWorkshopURLIDRe      = regexp.MustCompile(`(?i)(?:[?&]id=|/filedetails/?)(\d{5,32})`)

	weMutePropertyKeys = map[string]bool{
		"muteaudio": true, "audiomute": true, "mutemusic": true, "musicmute": true,
	}
	weDecibelPropertyKeys = map[string]bool{
		"dbvolume": true,
	}
	weEnablePropertyKeys = map[string]bool{
		"audioenable": true, "audioenabled": true,
		"musicenable": true, "musicenabled": true,
		"soundenable": true, "soundenabled": true,
		"bgmenable": true, "bgmenabled": true,
	}
	weBlockedPropertyKeys = map[string]bool{
		"__proto__": true, "prototype": true, "constructor": true,
	}
)

func sanitizeWEPropLabel(raw, fallback string) string {
	s := weHTMLTagRe.ReplaceAllString(raw, " ")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	s = strings.ReplaceAll(s, "&#160;", " ")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return fallback
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func asFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// DeriveSceneMuteProperties parses a Wallpaper Engine project.json object and
// returns property overrides that mute audio controls (sliders, mute toggles,
// enable switches, combo off-options) without disabling audio-reactive visualizers
// (ported from Mineradio-paused's analyzeSceneProperties).
func DeriveSceneMuteProperties(project map[string]any) map[string]any {
	out := map[string]any{"volume": 0}
	if project == nil {
		return out
	}
	general, _ := project["general"].(map[string]any)
	props, _ := general["properties"].(map[string]any)
	if len(props) == 0 {
		return out
	}
	seen := 0
	for rawKey, rawProp := range props {
		if seen >= maxSceneProperties {
			break
		}
		key := strings.TrimSpace(rawKey)
		if !weSafePropertyKeyRe.MatchString(key) || weBlockedPropertyKeys[strings.ToLower(key)] {
			continue
		}
		prop, ok := rawProp.(map[string]any)
		if !ok {
			continue
		}
		seen++

		pType, _ := prop["type"].(string)
		pType = strings.ToLower(strings.TrimSpace(pType))
		textVal, _ := prop["text"].(string)
		label := sanitizeWEPropLabel(textVal, key)
		hint := key + " " + label
		normKey := strings.NewReplacer("_", "", ".", "", "-", "").Replace(strings.ToLower(key))

		exactAudio := weAudioPropertyKeyRe.MatchString(key)
		explicitAudio := weAudioPropertyHintRe.MatchString(hint) ||
			weMutePropertyKeys[normKey] ||
			weDecibelPropertyKeys[normKey] ||
			weEnablePropertyKeys[normKey]
		visualOnly := weAudioVisualHintRe.MatchString(hint) && !explicitAudio
		if visualOnly {
			continue
		}
		isAudio := exactAudio || explicitAudio || weAudioStandaloneRe.MatchString(label)
		if !isAudio {
			continue
		}

		val := prop["value"]
		_, isBoolVal := val.(bool)
		_, isNumVal := asFloat64(val)
		minVal, hasMin := asFloat64(prop["min"])
		maxVal, hasMax := asFloat64(prop["max"])

		switch {
		case pType == "bool" || isBoolVal:
			out[key] = weMutePropertyKeys[normKey] || weMutePropertyHintRe.MatchString(hint)
		case pType == "slider" || isNumVal:
			if weDecibelPropertyKeys[normKey] || weAudioDecibelHintRe.MatchString(hint) || (hasMin && minVal < 0 && hasMax && maxVal <= 0) {
				if hasMin {
					out[key] = minVal
				} else {
					out[key] = -60
				}
			} else if (!hasMin || minVal <= 0) && (!hasMax || maxVal >= 0) {
				out[key] = 0
			} else if hasMin {
				out[key] = minVal
			}
		case pType == "combo":
			opts, _ := prop["options"].([]any)
			limit := min(len(opts), maxPropertyOptions)
			matched := false
			for i := 0; i < limit; i++ {
				opt, ok := opts[i].(map[string]any)
				if !ok {
					continue
				}
				lbl, _ := opt["label"].(string)
				if weAudioOffOptionHintRe.MatchString(lbl) {
					out[key] = opt["value"]
					matched = true
					break
				}
			}
			if !matched && exactAudio {
				for i := 0; i < limit; i++ {
					opt, ok := opts[i].(map[string]any)
					if !ok {
						continue
					}
					if f, ok := asFloat64(opt["value"]); ok && f == 0 {
						out[key] = opt["value"]
						break
					}
					if s, ok := opt["value"].(string); ok && strings.TrimSpace(s) == "0" {
						out[key] = opt["value"]
						break
					}
				}
			}
		}
	}
	return out
}

// DeriveSceneMutePropertiesFromFile reads project.json safely (stripping UTF-8 BOM)
// and computes Mineradio-compatible mute property overrides.
func DeriveSceneMutePropertiesFromFile(projectJSONPath string) map[string]any {
	fi, err := os.Stat(projectJSONPath)
	if err != nil || fi.IsDir() || fi.Size() <= 0 || fi.Size() > maxProjectJSONBytes {
		return map[string]any{"volume": 0}
	}
	b, err := os.ReadFile(projectJSONPath)
	if err != nil {
		return map[string]any{"volume": 0}
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var parsed map[string]any
	if err := json.Unmarshal(b, &parsed); err != nil {
		return map[string]any{"volume": 0}
	}
	return DeriveSceneMuteProperties(parsed)
}

func deriveWEWorkshopID(raw map[string]any, dirName string) string {
	for _, k := range []string{"workshopid", "workshopId", "publishedfileid", "publishedFileId"} {
		if v, ok := raw[k]; ok {
			s := strings.TrimSpace(strings.Trim(toSimpleString(v), `"`))
			if weWorkshopDigitsRe.MatchString(s) {
				return s
			}
		}
	}
	for _, k := range []string{"workshopurl", "workshopUrl", "url"} {
		if s, ok := raw[k].(string); ok {
			if m := weWorkshopURLIDRe.FindStringSubmatch(s); len(m) == 2 {
				return m[1]
			}
		}
	}
	if weWorkshopDigitsRe.MatchString(dirName) {
		return dirName
	}
	return filepath.Base(dirName)
}

func toSimpleString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}
