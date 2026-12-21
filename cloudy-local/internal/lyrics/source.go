package lyrics

import (
	"time"

	"netease-music-mygo/internal/music"
)

// FromSource makes the lines to show from a source's lyrics: its timed
// lines where it has some, each word on its own time where it gives them,
// else its LRC; with the translation and the romanization of each.
func FromSource(l *music.Lyrics) []Line {
	if l == nil {
		return nil
	}
	ms := func(n int64) time.Duration { return time.Duration(n) * time.Millisecond }
	var lines []Line
	for _, s := range l.Lines {
		line := Line{At: ms(s.Start), End: ms(s.End), Text: s.Text, Translation: s.Translation}
		if len(s.Words) > 0 {
			line.Timed = true
			for _, w := range s.Words {
				line.Words = append(line.Words, Word{Text: w.Text, Start: ms(w.Start), End: ms(w.End)})
			}
			if line.End <= line.At {
				if last := line.Words[len(line.Words)-1].End; last > line.At {
					line.End = last
				}
			}
		}
		lines = append(lines, line)
	}
	for i := range lines {
		if lines[i].End <= lines[i].At {
			end := lines[i].At + 6*time.Second
			if i+1 < len(lines) && lines[i+1].At > lines[i].At {
				end = min(end, lines[i+1].At)
			}
			lines[i].End = end
		}
		if !lines[i].Timed {
			lines[i].Words = SpreadWords(lines[i].Text, lines[i].At, lines[i].End)
		}
	}
	if len(lines) == 0 {
		lines = Build(l.LRC, l.Translation, "")
		if wl := parseWordLRC(l.LRC); len(wl) > 0 {
			hasWord := false
			for _, w := range wl {
				if w.Timed {
					hasWord = true
					break
				}
			}
			if hasWord {
				lines = KeepTranslations(wl, lines)
			}
		}
	}
	return AddRoman(lines, l.Roman)
}
