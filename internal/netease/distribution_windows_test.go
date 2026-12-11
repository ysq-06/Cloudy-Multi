package netease

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"netease-music-mygo/internal/distprofile"
)

func TestDistributionNetEaseSession(t *testing.T) {
	if !distprofile.Installed() {
		t.Skip("requires installed distribution linker flag")
	}
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	dev, own := &fakeKeychain{secrets: map[string][]byte{sessionSecret: []byte("MUSIC_U=synthetic-dev")}}, &fakeKeychain{secrets: map[string][]byte{}}
	devPath := useFakeKeychain(t, dev)
	if err := os.WriteFile(devPath, []byte("MUSIC_U=synthetic-dev-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldInstalled := installedSessionSecrets
	installedSessionSecrets = own
	t.Cleanup(func() { installedSessionSecrets = oldInstalled })
	const ownSession = "MUSIC_U=synthetic-installed"
	if b, err := readSession(); len(b) != 0 || !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Fatalf("missing installed keychain session: %v", err)
	}
	if err := writeSession([]byte(ownSession)); err != nil {
		t.Fatal(err)
	}
	if b, err := readSession(); string(b) != ownSession || err != nil {
		t.Fatalf("installed keychain round trip: %v", err)
	}
	deleteSession()
	if _, err := own.Get(sessionSecret); !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Fatalf("installed keychain was not cleared: %v", err)
	}
	own.missing = true
	if b, err := readSession(); len(b) != 0 || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing installed fallback session: %v", err)
	}
	if err := writeSession([]byte(ownSession)); err != nil {
		t.Fatal(err)
	}
	ownPath := filepath.Join(local, "Cloudy-Installed", "app", "session")
	if b, err := os.ReadFile(ownPath); string(b) != ownSession || err != nil {
		t.Fatalf("installed fallback file: %v", err)
	}
	if b, err := readSession(); string(b) != ownSession || err != nil {
		t.Fatalf("installed fallback round trip: %v", err)
	}
	deleteSession()
	if _, err := os.Stat(ownPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("installed fallback file was not cleared: %v", err)
	}
	if b, _ := dev.Get(sessionSecret); string(b) != "MUSIC_U=synthetic-dev" {
		t.Fatal("development keychain was modified")
	}
	if b, err := os.ReadFile(devPath); string(b) != "MUSIC_U=synthetic-dev-file" || err != nil {
		t.Fatalf("development fallback file was modified: %v", err)
	}
}
