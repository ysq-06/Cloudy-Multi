package lyrics

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	qrcKey1 = []byte("!@#)(NHL")
	qrcKey2 = []byte("123ZXC!@")
	qrcKey3 = []byte("!@#)(*$%")

	qrcOffsetTag = regexp.MustCompile(`^\[offset:\s*(-?\d+)\s*\]$`)
	qrcLineRe    = regexp.MustCompile(`^\[(\d+),(\d+)\](.*)$`)
	qrcWordRe    = regexp.MustCompile(`\((\d+),(\d+)\)`)
)

// IsHexEncoded reports whether s looks like a hex-encoded encrypted QRC payload.
func IsHexEncoded(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 16 || len(s)%2 != 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

// DecodeQRC decrypts and zlib-inflates a raw network QRC payload without mutating data.
func DecodeQRC(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%8 != 0 {
		return nil, errors.New("lyrics: invalid QRC ciphertext length")
	}
	buf := bytes.Clone(data)
	newQRCDes(qrcKey1, false).transformBytes(buf)
	newQRCDes(qrcKey2, true).transformBytes(buf)
	newQRCDes(qrcKey3, false).transformBytes(buf)

	zr, err := zlib.NewReader(bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("lyrics: QRC zlib open: %w", err)
	}
	defer zr.Close()

	out, err := io.ReadAll(io.LimitReader(zr, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("lyrics: QRC zlib read: %w", err)
	}
	return bytes.TrimPrefix(out, []byte{0xef, 0xbb, 0xbf}), nil
}

// DecodeQRCHex hex-decodes, decrypts, and decompresses a QQ Music QRC string.
func DecodeQRCHex(hexStr string) (string, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexStr))
	if err != nil {
		return "", fmt.Errorf("lyrics: QRC hex decode: %w", err)
	}
	out, err := DecodeQRC(raw)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// extractQRCContent unwraps the LyricContent attribute from QQ Music's QRC XML
// wrapper, falling back to substring extraction when XML contains unescaped text.
func extractQRCContent(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "LyricContent") {
		return raw
	}
	d := xml.NewDecoder(strings.NewReader(trimmed))
	d.Strict = false
	for {
		tok, err := d.Token()
		if err == io.EOF || (err != nil && tok == nil) {
			break
		}
		if se, ok := tok.(xml.StartElement); ok {
			if content := attr(se, "LyricContent"); content != "" {
				return content
			}
		}
	}
	const marker = `LyricContent="`
	idx := strings.Index(trimmed, marker)
	if idx < 0 {
		return raw
	}
	rest := trimmed[idx+len(marker):]
	end := -1
	if closeTag := strings.Index(rest, `/>`); closeTag >= 0 {
		end = strings.LastIndexByte(rest[:closeTag], '"')
	}
	if end < 0 {
		if closeAngle := strings.IndexByte(rest, '>'); closeAngle >= 0 {
			end = strings.LastIndexByte(rest[:closeAngle], '"')
		}
	}
	if end < 0 {
		end = strings.LastIndexByte(rest, '"')
	}
	if end < 0 {
		return raw
	}
	return html.UnescapeString(rest[:end])
}

// ParseQRC parses QQ Music QRC lyrics (either XML-wrapped or plain QRC text).
// Word timestamps in QRC are absolute milliseconds: "word(startMs,durMs)".
func ParseQRC(raw string) []Line {
	content := extractQRCContent(raw)
	var offset time.Duration
	var out []Line
	sawQRC := false

	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := qrcOffsetTag.FindStringSubmatch(line); m != nil {
			if ms, err := strconv.Atoi(m[1]); err == nil {
				offset = msec(ms)
			}
			continue
		}
		m := qrcLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		sawQRC = true
		startMs, _ := strconv.Atoi(m[1])
		durMs, _ := strconv.Atoi(m[2])
		body := m[3]

		at := max(0, msec(startMs)+offset)
		end := max(at, msec(startMs+durMs)+offset)
		l := Line{At: at, End: end}

		matches := qrcWordRe.FindAllStringSubmatchIndex(body, -1)
		if len(matches) == 0 {
			l.Text = strings.TrimSpace(body)
			if l.Text != "" {
				out = append(out, l)
			}
			continue
		}
		prevEnd := 0
		for _, wm := range matches {
			text := body[prevEnd:wm[0]]
			prevEnd = wm[1]
			if text == "" {
				continue
			}
			if strings.TrimSpace(text) == "" {
				if n := len(l.Words); n > 0 && !strings.HasSuffix(l.Words[n-1].Text, " ") {
					l.Words[n-1].Text += " "
				}
				continue
			}
			wStartMs, _ := strconv.Atoi(body[wm[2]:wm[3]])
			wDurMs, _ := strconv.Atoi(body[wm[4]:wm[5]])
			wStart := max(0, msec(wStartMs)+offset)
			wEnd := max(wStart, msec(wStartMs+wDurMs)+offset)
			l.Words = append(l.Words, Word{Text: text, Start: wStart, End: wEnd})
		}
		var b strings.Builder
		for _, w := range l.Words {
			b.WriteString(w.Text)
		}
		l.Text = strings.TrimSpace(b.String())
		if l.Text == "" {
			continue
		}
		if len(l.Words) > 0 {
			l.Timed = true
			if l.Words[0].Start < l.At {
				l.At = l.Words[0].Start
			}
			if last := l.Words[len(l.Words)-1].End; last > l.End {
				l.End = last
			}
		}
		out = append(out, l)
	}

	if !sawQRC {
		var lines []Line
		for _, l := range parseLRC(content) {
			if l.Text != "" {
				lines = append(lines, l)
			}
		}
		for i := range lines {
			end := lines[i].At + 6*time.Second
			if i+1 < len(lines) {
				end = min(end, lines[i+1].At)
			}
			lines[i].End = end
			lines[i].Words = SpreadWords(lines[i].Text, lines[i].At, end)
		}
		return lines
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	for i := range out {
		if !out[i].Timed {
			end := out[i].End
			if end <= out[i].At {
				end = out[i].At + 6*time.Second
				if i+1 < len(out) && out[i+1].At > out[i].At {
					end = min(end, out[i+1].At)
				}
				out[i].End = end
			}
			out[i].Words = SpreadWords(out[i].Text, out[i].At, out[i].End)
		}
	}
	return out
}

// ParseQRCRoman converts a QQ Music QRC romanization payload (XML or plain)
// into standard [mm:ss.xxx] LRC text. Plain LRC input is returned directly.
func ParseQRCRoman(raw string) string {
	content := extractQRCContent(raw)
	var b strings.Builder
	sawQRC := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		m := qrcLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		sawQRC = true
		startMs, _ := strconv.Atoi(m[1])
		text := strings.Join(strings.Fields(qrcWordRe.ReplaceAllString(m[3], "")), " ")
		if text == "" || text == "//" {
			continue
		}
		mins := startMs / 60000
		secs := (startMs % 60000) / 1000
		ms := startMs % 1000
		fmt.Fprintf(&b, "[%02d:%02d.%03d]%s\n", mins, secs, ms, text)
	}
	if !sawQRC {
		return content
	}
	return b.String()
}
