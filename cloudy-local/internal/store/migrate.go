package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"netease-music-mygo/internal/store/legacy"
)

const markerName = "migrated.json"

type FileMigration struct {
	Migrated bool `json:"migrated"`

	Size   int64     `json:"size"`
	MTime  time.Time `json:"mtime"`
	When   time.Time `json:"when"`
	Reason string    `json:"reason,omitempty"`
}

// Report contains the saved per-file state and any error reading the source
// directories or saving the migration marker.
type Report struct {
	Schema int                      `json:"schema"`
	Files  map[string]FileMigration `json:"files"`
	Err    error                    `json:"-"`
}

type migrator func(data []byte, dest string, previous FileMigration) error

// Migrate runs at startup before the app opens v2 data for writing. It
// records each attempt after its output has been committed and verified.
func Migrate(legacyDir, v2Dir string) Report {
	report := Report{Schema: 2, Files: map[string]FileMigration{}}
	marker := filepath.Join(v2Dir, markerName)
	var saved Report
	switch err := ReadJSON(marker, &saved); {
	case err == nil:
		if saved.Schema != report.Schema {
			report.Err = fmt.Errorf("unsupported migration schema %d", saved.Schema)
			return report
		}
		if saved.Files != nil {
			report.Files = saved.Files
		}
	case !errors.Is(err, os.ErrNotExist):
		report.Err = err
		return report
	}

	run := func(name string, migrate migrator) {
		source := filepath.Join(legacyDir, name)
		info, err := os.Stat(source)
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		previous := report.Files[name]
		current := previous
		if err == nil {
			size, mtime := info.Size(), info.ModTime().UTC()
			if previous.Migrated && previous.Reason == "" && previous.Size == size && previous.MTime.Equal(mtime) {
				return
			}
			var data []byte
			data, err = os.ReadFile(source)
			if err == nil {
				err = migrate(data, filepath.Join(v2Dir, name), previous)
			}
			if err == nil {
				current.Migrated, current.Size, current.MTime = true, size, mtime
				current.Reason = ""
			}
		}
		if err != nil {
			current.Reason = err.Error()
		}
		if current == previous {
			return
		}
		current.When = time.Now().UTC()
		report.Files[name] = current
		report.Err = errors.Join(report.Err, WriteJSON(marker, report))
	}

	for _, file := range []struct {
		name string
		fn   migrator
	}{
		{"downloads.json", convert(downloadsV2, mergeV2(mergeDownloads))},
		{"local-music.json", convert(localV2, keepV2)},
		{"session.json", convert(sessionV2, keepV2)},
		{"history.json", convert(historyV2, mergeV2(mergeHistory(500)))},
		{"recognized.json", convert(historyV2, mergeV2(mergeHistory(50)))},
		{"resume.json", convert(resumeV2, keepV2)},
		{"hearts-made.json", convert(heartsV2, mergeV2(mergeHearts))},
		{"own-covers.json", coversV2},
		{"loudness.json", loudnessV2[[2]float64, Loudness]},
		{"loudcurve.json", loudnessV2[[]byte, LoudCurve]},
		{"settings.json", settingsV2},
	} {
		run(file.name, file.fn)
	}

	// Queues use keepV2. A changed rollback copy can refresh the
	// marker, but never replaces jobs in a previously migrated queue.
	run("download-queue.json", convert(downloadQueueV2, keepV2))
	run("upload-queue.json", uploadMigration(0, filepath.Join(legacyDir, "upload-queue.json")))

	list := func(dir string) []os.DirEntry {
		entries, err := os.ReadDir(filepath.Join(legacyDir, dir))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			report.Err = errors.Join(report.Err, err)
		}
		return entries
	}
	for _, entry := range list("") {
		name := entry.Name()
		if id, ok := strings.CutPrefix(name, "upload-queue-"); ok && !entry.IsDir() {
			if n, err := strconv.ParseInt(strings.TrimSuffix(id, ".json"), 10, 64); strings.HasSuffix(id, ".json") && err == nil && n > 0 {
				run(name, uploadMigration(n, ""))
			}
		}
	}
	for _, account := range list("listening") {
		if uid, err := strconv.ParseInt(account.Name(), 10, 64); err != nil || uid < 0 || !account.IsDir() {
			continue
		}
		dir := filepath.Join("listening", account.Name())
		for _, entry := range list(dir) {
			name := entry.Name()
			switch {
			case name == "meta.json":
				run(filepath.ToSlash(filepath.Join(dir, name)), convert(func(v legacy.ListeningMeta) ListeningMeta { return ListeningMeta(v) }, keepV2))
			case name == "netease.json":
				run(filepath.ToSlash(filepath.Join(dir, name)), convert(netWeeksV2, mergeV2(mergeNetWeeks)))
			case strings.HasPrefix(name, "week-") && strings.HasSuffix(name, ".json"):
				run(filepath.ToSlash(filepath.Join(dir, name)), convert(listeningV2, mergeV2(mergeListening)))
			}
		}
	}
	return report
}

func convert[A, B any](fn func(A) B, save func(string, B, FileMigration) error) migrator {
	return func(data []byte, dest string, previous FileMigration) error {
		var old A
		if err := decode(data, &old); err != nil {
			return err
		}
		return save(dest, fn(old), previous)
	}
}

func keepV2[T any](dest string, old T, previous FileMigration) error {
	var current T
	err := ReadJSON(dest, &current)
	if errors.Is(err, os.ErrNotExist) {
		if previous.Migrated {
			// The app can remove a queue when it becomes empty.
			return nil
		}
		return WriteJSON(dest, old)
	}
	return err
}

func mergeV2[T any](merge func(T, T, time.Time) T) func(string, T, FileMigration) error {
	return func(dest string, old T, previous FileMigration) error {
		var current T
		switch err := ReadJSON(dest, &current); {
		case errors.Is(err, os.ErrNotExist):
			if !previous.Migrated {
				return WriteJSON(dest, old)
			}
		case err != nil:
			return err
		}
		return WriteJSON(dest, merge(current, old, previous.MTime))
	}
}
