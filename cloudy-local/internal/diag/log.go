package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const (
	diagName = "cloudy.log"
	diagMax  = 2 << 20 // bytes; past it the log moves to cloudy.log.1
)

var diag struct {
	mu   sync.Mutex
	path string
	f    *os.File
	size int64
}

// Start opens the log, after what was kept of the last launch, and
// notes which version is running.
func Start(version string) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return
	}
	Open(dir)
	Note("start: version %s", version)
}

// Open starts logging in dir and returns a function to close the log.
func Open(dir string) func() {
	diag.mu.Lock()
	defer diag.mu.Unlock()
	if diag.f != nil {
		return func() {}
	}
	os.MkdirAll(dir, 0o700)
	diag.path = filepath.Join(dir, diagName)
	diagOpen()
	return func() {
		diag.mu.Lock()
		defer diag.mu.Unlock()
		if diag.f != nil {
			diag.f.Close()
		}
		diag.f, diag.path, diag.size = nil, "", 0
	}
}

// diagOpen opens the log to add to it. The caller holds diag.mu.
func diagOpen() {
	f, err := os.OpenFile(diag.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		diag.f = nil
		return
	}
	diag.f = f
	diag.size = 0
	if st, err := f.Stat(); err == nil {
		diag.size = st.Size()
	}
}

// Path is where the log is, or "" before Start.
func Path() string {
	diag.mu.Lock()
	defer diag.mu.Unlock()
	if diag.f != nil {
		diag.f.Sync()
	}
	return diag.path
}

// Note adds a line to the log, if it is open.
func Note(format string, args ...any) {
	diag.mu.Lock()
	defer diag.mu.Unlock()
	if diag.f == nil {
		return
	}
	line := time.Now().Format("2006-01-02 15:04:05.000 ") + fmt.Sprintf(format, args...)
	line = strings.ReplaceAll(line, "\n", " ") + "\n"
	n, _ := diag.f.WriteString(line)
	diag.size += int64(n)
	if diag.size > diagMax {
		diag.f.Close()
		// Windows renames onto no file that exists.
		os.Remove(diag.path + ".1")
		os.Rename(diag.path, diag.path+".1")
		diagOpen()
	}
}
