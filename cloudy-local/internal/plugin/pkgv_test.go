package plugin

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func buildSyntheticScenePkg(t *testing.T, texName string, texBody []byte) string {
	t.Helper()
	var buf bytes.Buffer
	ver := []byte("PKGV0023")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(ver)))
	buf.Write(ver)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(texName)))
	buf.WriteString(texName)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(texBody)))
	buf.Write(texBody)

	dir := filepath.Join(t.TempDir(), "123456")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkgPath := filepath.Join(dir, "scene.pkg")
	if err := os.WriteFile(pkgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return pkgPath
}

func buildTEXV0005Wrapper(w, h uint32, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteString("TEXV0005\x00TEXI0001\x00")
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))  // format
	_ = binary.Write(&b, binary.LittleEndian, uint32(34)) // flags
	_ = binary.Write(&b, binary.LittleEndian, w)
	_ = binary.Write(&b, binary.LittleEndian, h)
	_ = binary.Write(&b, binary.LittleEndian, w)
	_ = binary.Write(&b, binary.LittleEndian, h)
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	b.WriteString("TEXB0004\x00")
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0xFFFFFFFF))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))
	_ = binary.Write(&b, binary.LittleEndian, w)
	_ = binary.Write(&b, binary.LittleEndian, h)
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
	b.Write(payload)
	return b.Bytes()
}

func TestPKGVProbeAndExtractSyntheticMP4(t *testing.T) {
	mp4Payload := append([]byte{0x00, 0x00, 0x00, 0x18}, []byte("ftypmp42\x00\x00\x00\x00mp42mp41")...)
	mp4Payload = append(mp4Payload, bytes.Repeat([]byte{0xAA}, 256)...)
	tex := buildTEXV0005Wrapper(1920, 1080, mp4Payload)
	pkgPath := buildSyntheticScenePkg(t, "materials/bg.tex", tex)

	kind, entry, w, h := ProbeScenePkgMediaKind(pkgPath)
	if kind != "video" || entry != "materials/bg.tex" || w != 1920 || h != 1080 {
		t.Fatalf("ProbeScenePkgMediaKind = (%q, %q, %d, %d), want video/materials/bg.tex/1920/1080", kind, entry, w, h)
	}

	cacheDir := filepath.Join(t.TempDir(), "cache")
	media, err := ExtractScenePkgMedia(pkgPath, cacheDir)
	if err != nil {
		t.Fatalf("ExtractScenePkgMedia: %v", err)
	}
	if media.Kind != "video" || media.Ext != ".mp4" {
		t.Fatalf("media = %+v", media)
	}
	got, err := os.ReadFile(media.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, mp4Payload) {
		t.Fatalf("extracted mp4 bytes mismatch: got %d, want %d", len(got), len(mp4Payload))
	}

	// ValidateBackdropSpec accepts kind=scene within allowedRoots.
	root := filepath.Dir(filepath.Dir(pkgPath))
	spec, err := ValidateBackdropSpec(HostBackdropSpec{
		ID:      "workshop",
		Targets: []string{"home"},
		Kind:    "scene",
		Path:    pkgPath,
	}, []string{root})
	if err != nil {
		t.Fatalf("ValidateBackdropSpec scene failed: %v", err)
	}
	if spec.Kind != "scene" || spec.Path != pkgPath {
		t.Fatalf("unexpected normalized spec: %+v", spec)
	}
}

func TestPKGVRealWorkshop3397124719(t *testing.T) {
	pkgPath := `D:\Steam\steamapps\workshop\content\431960\3397124719\scene.pkg`
	if _, err := os.Stat(pkgPath); err != nil {
		t.Skip("local workshop 3397124719 not present")
	}
	kind, entry, w, h := ProbeScenePkgMediaKind(pkgPath)
	if kind != "video" {
		t.Fatalf("expected video in 3397124719 scene.pkg, got %q (%q %dx%d)", kind, entry, w, h)
	}
	t.Logf("3397124719: kind=%s entry=%s size=%dx%d", kind, entry, w, h)

	cacheDir := t.TempDir()
	media, err := ExtractScenePkgMedia(pkgPath, cacheDir)
	if err != nil {
		t.Fatalf("ExtractScenePkgMedia: %v", err)
	}
	fi, err := os.Stat(media.Path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 10_000_000 {
		t.Fatalf("extracted mp4 unexpectedly small: %d", fi.Size())
	}
	t.Logf("extracted %s (%d bytes)", media.Path, fi.Size())
}
