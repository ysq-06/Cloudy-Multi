package lx

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// OverlapReport summarizes how a candidate LX entry compares against existing entries.
type OverlapReport struct {
	ExactMatchIndex int      // index in existing, valid when ExactMatchName is set
	ExactMatchName  string   // non-empty when an existing entry has the same normalized script hash or BaseURL
	MatchedHosts    []string // API hosts shared with existing entries
	TotalHosts      int      // total extracted non-generic API hosts in the candidate entry
	BestMatchName   string   // existing entry with the largest host overlap
	BestMatchCount  int      // number of hosts shared with BestMatchName
}

var lxHostRe = regexp.MustCompile(`https?://([a-zA-Z0-9.-]+)`)

func isGenericLXHost(h string) bool {
	if h == "" || !strings.Contains(h, ".") {
		return true
	}
	for _, skip := range []string{
		"127.0.0.1", "localhost", "example.com", "w3.org",
		"github.com", "raw.githubusercontent.com", "gitee.com",
		"music.126.net", "music.163.com", "p1.music.126.net", "p2.music.126.net",
		"y.qq.com", "y.gtimg.cn", "u.y.qq.com", "c.y.qq.com",
		"dl.stream.qqmusic.qq.com", "ws.stream.qqmusic.qq.com", "isure6.stream.qqmusic.qq.com",
		"www.kuwo.cn", "www.kugou.com", "music.migu.cn", "t.me",
	} {
		if h == skip {
			return true
		}
	}
	if strings.HasSuffix(h, ".music.126.net") || strings.HasSuffix(h, ".stream.qqmusic.qq.com") || strings.HasSuffix(h, ".gtimg.cn") {
		return true
	}
	return false
}

// ExtractAPIHosts returns sorted, deduplicated upstream API hostnames referenced by an LX entry.
func ExtractAPIHosts(e Entry) []string {
	seen := map[string]bool{}
	add := func(raw string) {
		h := strings.ToLower(strings.TrimSpace(raw))
		if i := strings.IndexByte(h, ':'); i >= 0 {
			h = h[:i]
		}
		if isGenericLXHost(h) {
			return
		}
		seen[h] = true
	}
	if strings.TrimSpace(e.BaseURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(e.BaseURL)); err == nil {
			add(u.Hostname())
		}
	}
	if strings.TrimSpace(e.Script) != "" {
		for _, m := range lxHostRe.FindAllStringSubmatch(e.Script, 256) {
			if len(m) > 1 {
				add(m[1])
			}
		}
	}
	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}

func scriptDigest(script string) string {
	norm := strings.TrimSpace(strings.ReplaceAll(script, "\r\n", "\n"))
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// CheckOverlap compares candidate against existing LX entries to spot exact
// duplicates and shared upstream API hosts during import.
func CheckOverlap(candidate Entry, existing []Entry) OverlapReport {
	var rep OverlapReport
	candDigest := scriptDigest(candidate.Script)
	candURL := strings.TrimRight(strings.ToLower(strings.TrimSpace(candidate.BaseURL)), "/")
	candHosts := ExtractAPIHosts(candidate)
	rep.TotalHosts = len(candHosts)

	sharedAll := map[string]bool{}
	for i, ex := range existing {
		if candidate.ID != "" && ex.ID == candidate.ID {
			continue
		}
		if candDigest != "" && scriptDigest(ex.Script) == candDigest {
			rep.ExactMatchIndex = i
			rep.ExactMatchName = ex.Name
			return rep
		}
		if candURL != "" && strings.TrimRight(strings.ToLower(strings.TrimSpace(ex.BaseURL)), "/") == candURL {
			rep.ExactMatchIndex = i
			rep.ExactMatchName = ex.Name
			return rep
		}
		if len(candHosts) == 0 {
			continue
		}
		exSet := map[string]bool{}
		for _, h := range ExtractAPIHosts(ex) {
			exSet[h] = true
		}
		count := 0
		for _, h := range candHosts {
			if exSet[h] {
				count++
				sharedAll[h] = true
			}
		}
		if count > rep.BestMatchCount {
			rep.BestMatchCount = count
			rep.BestMatchName = ex.Name
		}
	}
	if len(sharedAll) > 0 {
		rep.MatchedHosts = make([]string, 0, len(sharedAll))
		for h := range sharedAll {
			rep.MatchedHosts = append(rep.MatchedHosts, h)
		}
		slices.Sort(rep.MatchedHosts)
	}
	return rep
}
