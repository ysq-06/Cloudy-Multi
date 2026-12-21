package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/internal/update"
)

type localPrevSpec struct {
	Version string
	Path    string
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}

func main() {
	var (
		version    = flag.String("version", "", "release version without leading v (e.g. 1.16)")
		repo       = flag.String("repo", "", "GitHub owner/repo (e.g. ysq-06/Cloudy-Multi)")
		target     = flag.String("target", "windows-amd64", "update target")
		dir        = flag.String("dir", "", "staging directory containing app files to archive")
		entries    = flag.String("entries", "Cloudy-Multi.exe,LICENSE,Cloudy-Multi.ico", "comma-separated entries in dir")
		outDir     = flag.String("out", "", "output directory for archive, deltas, and update-<target>.json")
		keyFile    = flag.String("key", "", "path to Ed25519 private key (or set MYGO_UPDATER_PRIVATE_KEY)")
		pubKeyStr  = flag.String("pub", "", "expected Ed25519 public key (base64) for self-verification")
		notesFile  = flag.String("notes", "", "optional markdown file for release notes")
		tagPrefix  = flag.String("tag-prefix", "v", "release tag prefix")
		archiveTpl = flag.String("archive-name", "", "optional archive file name")
		deltasN    = flag.Int("deltas", 3, "number of previous versions to generate delta updates from (0 to disable)")
		feedURL    = flag.String("feed", "", "published manifest URL to discover previous archives (defaults to GitHub latest)")
		skipVerify = flag.Bool("verify-deltas", false, "verify each generated delta round-trips via update.ApplyDelta")
		prevFlags  multiFlag
	)
	flag.Var(&prevFlags, "prev-archive", "local previous archive override as <version>=<path.tar.gz> (repeatable)")
	flag.Parse()

	if *version == "" || *repo == "" || *dir == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "usage: cloudy-delta-sign -version <ver> -repo <owner/repo> -dir <stage> -out <dir> [-key <path>] [-pub <base64>] [-notes <file>] [-deltas 3] [-prev-archive ver=path]")
		os.Exit(2)
	}
	ver := strings.TrimPrefix(strings.TrimSpace(*version), "v")
	keyText := strings.TrimSpace(os.Getenv("MYGO_UPDATER_PRIVATE_KEY"))
	if keyText == "" {
		if *keyFile == "" {
			fatalf("missing signing key: set MYGO_UPDATER_PRIVATE_KEY or pass -key")
		}
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			fatalf("read private key: %v", err)
		}
		keyText = strings.TrimSpace(string(b))
	}
	priv, err := update.ParsePrivateKey(keyText)
	if err != nil {
		fatalf("%v", err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	if expectPub := strings.TrimSpace(*pubKeyStr); expectPub != "" {
		ep, err := update.ParsePublicKey(expectPub)
		if err != nil {
			fatalf("%v", err)
		}
		if !ep.Equal(pub) {
			fatalf("private key does not match expected public key")
		}
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("mkdir out: %v", err)
	}
	archiveName := strings.TrimSpace(*archiveTpl)
	if archiveName == "" {
		archiveName = fmt.Sprintf("Cloudy-Multi-%s-%s.tar.gz", ver, *target)
	}
	archivePath := filepath.Join(*outDir, archiveName)
	list := strings.Split(*entries, ",")
	for i := range list {
		list[i] = strings.TrimSpace(list[i])
	}

	size, sig, digest, err := writeSignedFile(archivePath, priv, func(w io.Writer) error {
		return update.WriteArchive(w, *dir, list)
	})
	if err != nil {
		fatalf("write archive: %v", err)
	}

	notes := ""
	if *notesFile != "" {
		nb, err := os.ReadFile(*notesFile)
		if err != nil {
			fatalf("read notes: %v", err)
		}
		notes = strings.TrimSpace(string(nb))
	}

	m := update.Manifest{
		Version:   ver,
		Notes:     notes,
		Date:      time.Now().UTC().Format(time.RFC3339),
		URL:       fmt.Sprintf("https://github.com/%s/releases/download/%s%s/%s", *repo, *tagPrefix, ver, archiveName),
		Size:      size,
		Signature: sig,
	}

	// Build delta updates from local overrides and/or published manifest history.
	if *deltasN > 0 {
		var locals []localPrevSpec
		for _, raw := range prevFlags {
			v, p, ok := strings.Cut(raw, "=")
			v = strings.TrimPrefix(strings.TrimSpace(v), "v")
			p = strings.TrimSpace(p)
			if !ok || v == "" || p == "" {
				fatalf("invalid -prev-archive %q (want ver=path)", raw)
			}
			locals = append(locals, localPrevSpec{Version: v, Path: p})
		}
		if len(locals) > 0 {
			makeLocalDeltas(priv, pub, locals, *repo, *tagPrefix, *target, ver, *dir, list, *outDir, &m, *deltasN, *skipVerify)
		} else {
			feed := strings.TrimSpace(*feedURL)
			if feed == "" {
				feed = fmt.Sprintf("https://github.com/%s/releases/latest/download/%s", *repo, update.ManifestName(*target))
			}
			makeRemoteDeltas(priv, pub, feed, *repo, *tagPrefix, *target, ver, *dir, list, *outDir, &m, *deltasN, *skipVerify)
		}
	}

	manifestPath := filepath.Join(*outDir, update.ManifestName(*target))
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(manifestPath, append(mb, '\n'), 0o644); err != nil {
		fatalf("write manifest: %v", err)
	}

	fmt.Printf("archive:  %s (%d bytes)\n", archivePath, size)
	fmt.Printf("manifest: %s\n", manifestPath)
	fmt.Printf("sha256:   %x\n", digest)
	fmt.Printf("deltas:   %d\n", len(m.Deltas))
	for _, d := range m.Deltas {
		pct := float64(d.Size) / float64(m.Size) * 100
		fmt.Printf("  from %-8s -> %d bytes (%.1f%% of full, saved %.1f%%) %s\n", d.From, d.Size, pct, 100-pct, d.URL)
	}
	fmt.Printf("verified: %v\n", strings.TrimSpace(*pubKeyStr) != "")
}

func makeLocalDeltas(priv ed25519.PrivateKey, pub ed25519.PublicKey, locals []localPrevSpec, repo, tagPrefix, target, ver, newDir string, newEntries []string, outDir string, m *update.Manifest, maxN int, verify bool) {
	work, err := os.MkdirTemp("", "cloudy-delta-local-*")
	if err != nil {
		fatalf("temp dir: %v", err)
	}
	defer os.RemoveAll(work)
	count := 0
	for i, lp := range locals {
		if count >= maxN || update.Compare(lp.Version, ver) >= 0 {
			continue
		}
		if slices.ContainsFunc(m.Deltas, func(d update.Delta) bool { return d.From == lp.Version }) {
			continue
		}
		// Record archive info so subsequent releases can keep building deltas if needed.
		prevSize, prevSig, err := signExistingFile(lp.Path, priv)
		if err != nil {
			warnf("skip local delta from %s: %v", lp.Version, err)
			continue
		}
		prevName := filepath.Base(lp.Path)
		prevURL := fmt.Sprintf("https://github.com/%s/releases/download/%s%s/%s", repo, tagPrefix, lp.Version, prevName)
		if len(m.Previous) < maxN-1 {
			m.Previous = append(m.Previous, update.Archive{
				Version:   lp.Version,
				URL:       prevURL,
				Size:      prevSize,
				Signature: prevSig,
			})
		}
		deltaName := fmt.Sprintf("Cloudy-Multi-%s-%s-from-%s.delta", ver, target, lp.Version)
		deltaPath := filepath.Join(outDir, deltaName)
		d, err := buildDeltaFromArchive(priv, lp.Version, lp.Path, filepath.Join(work, strconv.Itoa(i)), deltaPath, ver, newDir, newEntries, verify)
		if err != nil {
			warnf("skip local delta from %s: %v", lp.Version, err)
			continue
		}
		if d.Size >= m.Size {
			_ = os.Remove(deltaPath)
			warnf("skip delta from %s: %d bytes >= full archive %d bytes", lp.Version, d.Size, m.Size)
			continue
		}
		_ = pub
		d.URL = fmt.Sprintf("https://github.com/%s/releases/download/%s%s/%s", repo, tagPrefix, ver, deltaName)
		m.Deltas = append(m.Deltas, d)
		count++
	}
}

func makeRemoteDeltas(priv ed25519.PrivateKey, pub ed25519.PublicKey, feed, repo, tagPrefix, target, ver, newDir string, newEntries []string, outDir string, m *update.Manifest, maxN int, verify bool) {
	published, err := fetchManifest(feed)
	if err != nil {
		warnf("no delta updates from %s: %v", feed, err)
		return
	}
	earlier := []update.Archive{{
		Version:   published.Version,
		URL:       published.URL,
		Size:      published.Size,
		Signature: published.Signature,
	}}
	earlier = append(earlier, published.Previous...)

	var bases []update.Archive
	for _, a := range earlier {
		if len(bases) >= maxN {
			break
		}
		if a.Version == "" || update.Compare(a.Version, ver) >= 0 {
			continue
		}
		if slices.ContainsFunc(bases, func(b update.Archive) bool { return b.Version == a.Version }) {
			continue
		}
		bases = append(bases, a)
	}
	if len(bases) == 0 {
		warnf("no earlier published version found in %s", feed)
		return
	}
	m.Previous = bases[:min(len(bases), maxN-1)]

	work, err := os.MkdirTemp("", "cloudy-delta-remote-*")
	if err != nil {
		warnf("temp dir: %v", err)
		return
	}
	defer os.RemoveAll(work)

	for i, base := range bases {
		baseDir := filepath.Join(work, strconv.Itoa(i))
		if err := os.MkdirAll(baseDir, 0o755); err != nil {
			warnf("skip delta from %s: %v", base.Version, err)
			continue
		}
		archivePath := filepath.Join(baseDir, "archive.tar.gz")
		if err := downloadSigned(base.URL, base.Size, base.Signature, pub, archivePath); err != nil {
			warnf("skip delta from %s: %v", base.Version, err)
			continue
		}
		deltaName := fmt.Sprintf("Cloudy-Multi-%s-%s-from-%s.delta", ver, target, base.Version)
		deltaPath := filepath.Join(outDir, deltaName)
		d, err := buildDeltaFromArchive(priv, base.Version, archivePath, baseDir, deltaPath, ver, newDir, newEntries, verify)
		if err != nil {
			warnf("skip delta from %s: %v", base.Version, err)
			continue
		}
		if d.Size >= m.Size {
			_ = os.Remove(deltaPath)
			warnf("skip delta from %s: %d bytes >= full archive %d bytes", base.Version, d.Size, m.Size)
			continue
		}
		d.URL = fmt.Sprintf("https://github.com/%s/releases/download/%s%s/%s", repo, tagPrefix, ver, deltaName)
		m.Deltas = append(m.Deltas, d)
	}
}

func buildDeltaFromArchive(priv ed25519.PrivateKey, fromVer, archivePath, work, deltaPath, toVer, newDir string, newEntries []string, verify bool) (update.Delta, error) {
	oldDir := filepath.Join(work, "old")
	_ = os.RemoveAll(oldDir)
	f, err := os.Open(archivePath)
	if err != nil {
		return update.Delta{}, err
	}
	err = update.ExtractArchive(f, oldDir)
	f.Close()
	if err != nil {
		return update.Delta{}, fmt.Errorf("extract %s: %w", archivePath, err)
	}
	size, sig, _, err := writeSignedFile(deltaPath, priv, func(w io.Writer) error {
		return update.WriteDelta(w, fromVer, toVer, oldDir, newDir, newEntries)
	})
	if err != nil {
		_ = os.Remove(deltaPath)
		return update.Delta{}, fmt.Errorf("write delta: %w", err)
	}
	if verify {
		df, err := os.Open(deltaPath)
		if err != nil {
			return update.Delta{}, err
		}
		appliedDir := filepath.Join(work, "applied")
		_ = os.RemoveAll(appliedDir)
		err = update.ApplyDelta(df, size, fromVer, toVer, oldDir, appliedDir)
		df.Close()
		if err != nil {
			_ = os.Remove(deltaPath)
			return update.Delta{}, fmt.Errorf("round-trip ApplyDelta failed: %w", err)
		}
		for _, ent := range newEntries {
			wantB, err1 := os.ReadFile(filepath.Join(newDir, ent))
			gotB, err2 := os.ReadFile(filepath.Join(appliedDir, ent))
			if err1 != nil || err2 != nil {
				return update.Delta{}, fmt.Errorf("verify read %s: %v / %v", ent, err1, err2)
			}
			if sha256.Sum256(wantB) != sha256.Sum256(gotB) {
				return update.Delta{}, fmt.Errorf("verify mismatch on %s", ent)
			}
		}
		fmt.Printf("verified round-trip ApplyDelta: %s -> %s (all %d files byte-identical)\n", fromVer, toVer, len(newEntries))
	}
	return update.Delta{From: fromVer, Size: size, Signature: sig}, nil
}

func writeSignedFile(path string, priv ed25519.PrivateKey, write func(io.Writer) error) (int64, string, []byte, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, "", nil, err
	}
	h := sha256.New()
	err = write(io.MultiWriter(f, h))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, "", nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, "", nil, err
	}
	digest := h.Sum(nil)
	return info.Size(), update.Sign(priv, digest), digest, nil
}

func signExistingFile(path string, priv ed25519.PrivateKey) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, update.Sign(priv, h.Sum(nil)), nil
}

func fetchManifest(feed string) (*update.Manifest, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi-DeltaSign/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m update.Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, update.MaxManifestSize)).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func downloadSigned(u string, size int64, signature string, pub ed25519.PublicKey, dst string) error {
	client := &http.Client{Timeout: 10 * time.Minute}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi-DeltaSign/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", u, resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != size {
		return fmt.Errorf("download %s: got %d bytes, want %d", u, n, size)
	}
	return update.Verify(pub, h.Sum(nil), signature)
}

func warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "cloudy-delta-sign: warning: "+format+"\n", args...)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "cloudy-delta-sign: "+format+"\n", args...)
	os.Exit(1)
}
