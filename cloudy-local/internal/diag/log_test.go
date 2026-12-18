package diag

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Past its size, the log moves aside and starts again, keeping one before.
func TestDiagLogRotates(t *testing.T) {
	dir := t.TempDir()
	t.Cleanup(Open(dir))
	path := filepath.Join(dir, "cloudy.log")
	if Path() != path {
		t.Fatal(Path())
	}
	line := strings.Repeat("x", 1000)
	for range diagMax/1000 + 10 {
		Note("%s", line)
	}
	old, err := os.Stat(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := os.Stat(path)
	if old.Size() <= diagMax || cur.Size() >= diagMax {
		t.Errorf("sizes after rotating: %d and %d", old.Size(), cur.Size())
	}
}
