package download

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"netease-music-mygo/internal/music"
)

// Layout is how downloads are put in the download folder: Folder, the
// folders a song goes in, and Name, what its file is called, each a
// template of the song's details (#83). Folder's "/" parts folders; empty,
// songs go in the folder itself. Name empty is DefaultName.
//
//	{title}   the song's name
//	{artist}  its artists, "A, B"; in Folder, the first alone
//	{album}   its album
//	{track}   its number in the album, two digits
//	{disc}    its disc's
//	{quality} its audio quality label (e.g. FLAC, Hi-Res, 320k, 128k)
type Layout struct {
	Folder string
	Name   string
}

// DefaultName is what a song's file was always called.
const DefaultName = "{artist} - {title}"

// The presets the settings offer, the first of each the default.
var (
	FolderPresets = []string{"", "{artist}", "{artist}/{album}", "{album}"}
	NamePresets   = []string{
		DefaultName,
		"{title} - {artist}",
		"{track} - {title}",
		"{title}",
		"{artist} - {title} - {quality}",
		"{title} - {artist} - {quality}",
	}
)

// QualityLabel formats a stream's quality or requested level for file naming.
func QualityLabel(actual, fallback string) string {
	pick := strings.ToLower(strings.TrimSpace(actual))
	if pick == "" {
		pick = strings.ToLower(strings.TrimSpace(fallback))
	}
	switch pick {
	case "jymaster", "master":
		return "超清母带"
	case "hires", "flac24bit", "hr":
		return "Hi-Res"
	case "lossless", "flac", "sq":
		return "FLAC"
	case "exhigh", "high", "320k", "320":
		return "320k"
	case "higher", "192k", "192":
		return "192k"
	case "standard", "128k", "128":
		return "128k"
	default:
		if pick == "" {
			return ""
		}
		return clean(actual)
	}
}

// BuildNameTemplate joins tokens (subset of "{artist}", "{title}", "{quality}")
// using sep as the connector.
func BuildNameTemplate(order []string, sep string) string {
	var parts []string
	seen := map[string]bool{}
	for _, tok := range order {
		switch tok {
		case "{artist}", "{title}", "{quality}":
			if !seen[tok] {
				seen[tok] = true
				parts = append(parts, tok)
			}
		}
	}
	if len(parts) == 0 {
		return DefaultName
	}
	return strings.Join(parts, sep)
}

// ParseNameTemplate detects whether tmpl consists of distinct "{artist}",
// "{title}", "{quality}" tokens joined by a single uniform separator.
func ParseNameTemplate(tmpl string) (order []string, sep string, ok bool) {
	tmpl = strings.TrimSpace(tmpl)
	if tmpl == "" {
		return []string{"{artist}", "{title}"}, " - ", true
	}
	rest := tmpl
	known := []string{"{artist}", "{title}", "{quality}"}
	seen := map[string]bool{}
	firstSep := true
	for len(rest) > 0 {
		matched := ""
		for _, tok := range known {
			if strings.HasPrefix(rest, tok) {
				matched = tok
				break
			}
		}
		if matched == "" || seen[matched] {
			return nil, "", false
		}
		seen[matched] = true
		order = append(order, matched)
		rest = rest[len(matched):]
		if len(rest) == 0 {
			break
		}
		nextIdx := len(rest)
		for _, tok := range known {
			if idx := strings.Index(rest, tok); idx >= 0 && idx < nextIdx {
				nextIdx = idx
			}
		}
		if nextIdx == len(rest) {
			return nil, "", false
		}
		curSep := rest[:nextIdx]
		if firstSep {
			sep = curSep
			firstSep = false
		} else if curSep != sep {
			return nil, "", false
		}
		rest = rest[nextIdx:]
	}
	if len(order) == 0 {
		return nil, "", false
	}
	if firstSep {
		sep = " - "
	}
	return order, sep, true
}

// maxRel is how long a song's path in the download folder may run, in
// characters, so as to stay well under Windows' 260 with the folder's own.
const maxRel = 160

// RelPath is where tr, of format ext, goes in the download folder by l: its
// folders and file name, joined by the system's separator. A template that
// says nothing of the song, or leaves a path too long, falls back to the
// folder itself and DefaultName.
func (l Layout) RelPath(tr music.Track, ext string) string {
	return l.RelPathWithQuality(tr, ext, "")
}

// RelPathWithQuality is RelPath with {quality} filled using qualityLabel.
func (l Layout) RelPathWithQuality(tr music.Track, ext, qualityLabel string) string {
	ext = strings.TrimPrefix(strings.ToLower(ext), ".")
	name := strings.TrimSpace(l.Name)
	if name == "" {
		name = DefaultName
	}
	file := fillWithQuality(name, tr, false, qualityLabel)
	if file == "" {
		file = fillWithQuality(DefaultName, tr, false, qualityLabel)
	}
	parts := []string{}
	for _, seg := range strings.Split(strings.ReplaceAll(l.Folder, "\\", "/"), "/") {
		if seg = strings.TrimSpace(seg); seg == "" {
			continue
		}
		if f := fillWithQuality(seg, tr, true, qualityLabel); f != "" {
			parts = append(parts, truncate(f, 60))
		}
	}
	parts = append(parts, truncate(file, 120)+"."+ext)
	rel := filepath.Join(parts...)
	if utf8.RuneCountInString(rel) > maxRel {
		return FileName(tr, ext)
	}
	return rel
}

// fill is a template filled with tr's details, made a name a file system
// takes: "" if nothing of the song is in it.
func fill(tmpl string, tr music.Track, folder bool) string {
	return fillWithQuality(tmpl, tr, folder, "")
}

func fillWithQuality(tmpl string, tr music.Track, folder bool, qualityLabel string) string {
	artist := strings.TrimSpace(tr.ArtistNames())
	if folder && len(tr.Artists) > 0 {
		artist = strings.TrimSpace(tr.Artists[0].Name)
	}
	if artist == "" {
		artist = "未知歌手"
	}
	title := strings.TrimSpace(tr.Name)
	if title == "" {
		title = "未知歌曲"
	}
	album := strings.TrimSpace(tr.Album.Name)
	if album == "" {
		album = "未知专辑"
	}
	num := func(n int) string {
		if n <= 0 {
			return ""
		}
		return fmt.Sprintf("%02d", n)
	}
	r := strings.NewReplacer(
		"{title}", clean(title), "{artist}", clean(artist), "{album}", clean(album),
		"{track}", num(tr.No), "{disc}", num(tr.Disc), "{quality}", clean(strings.TrimSpace(qualityLabel)),
	)
	out := r.Replace(tmpl)
	if out == tmpl && !strings.Contains(tmpl, "{") {
		// Words of its own, a folder named so: kept, cleaned.
		out = clean(out)
	}
	return tidy(out)
}

// tidy takes off what an empty field leaves at either end, as "- " where
// there was no number, and what Windows refuses at the end of a name.
func tidy(s string) string {
	for {
		t := strings.Trim(s, " ._")
		t = strings.TrimPrefix(t, "- ")
		t = strings.TrimSuffix(t, " -")
		t = strings.Trim(t, " ._-")
		if t == s {
			break
		}
		s = t
	}
	switch strings.ToUpper(s) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "LPT1", "LPT2", "LPT3":
		s += "_"
	}
	return s
}

// FetchAs is Fetch, the song put in dir as l lays it out.
func FetchAs(ctx context.Context, src music.Download, tr music.Track, level, dir string, l Layout, progress Progress) (File, error) {
	return fetch(ctx, src, tr, level, dir, l, progress)
}
