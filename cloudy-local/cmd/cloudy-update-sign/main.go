package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// manifest matches github.com/egoist/mygo/internal/update.Manifest.
type manifest struct {
	Version   string `json:"version"`
	Notes     string `json:"notes,omitempty"`
	Date      string `json:"date,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

func main() {
	var (
		version    = flag.String("version", "", "release version without leading v (e.g. 1.15)")
		repo       = flag.String("repo", "", "GitHub owner/repo (e.g. ysq-06/Cloudy-Multi)")
		target     = flag.String("target", "windows-amd64", "update target")
		dir        = flag.String("dir", "", "staging directory containing app files to archive")
		entries    = flag.String("entries", "Cloudy-Multi.exe,LICENSE,Cloudy-Multi.ico", "comma-separated entries in dir")
		outDir     = flag.String("out", "", "output directory for archive and update-<target>.json")
		keyFile    = flag.String("key", "", "path to Ed25519 private key (or set MYGO_UPDATER_PRIVATE_KEY)")
		pubKeyStr  = flag.String("pub", "", "expected Ed25519 public key (base64) for self-verification")
		notesFile  = flag.String("notes", "", "optional markdown file for release notes")
		tagPrefix  = flag.String("tag-prefix", "v", "release tag prefix")
		archiveTpl = flag.String("archive-name", "", "optional archive file name")
	)
	flag.Parse()

	if *version == "" || *repo == "" || *dir == "" || *outDir == "" {
		fmt.Fprintln(os.Stderr, "usage: cloudy-update-sign -version <ver> -repo <owner/repo> -dir <stage> -out <dir> [-key <path>] [-pub <base64>] [-notes <file>]")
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
	privBytes, err := base64.StdEncoding.DecodeString(keyText)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		fatalf("invalid update private key")
	}
	priv := ed25519.PrivateKey(privBytes)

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

	f, err := os.Create(archivePath)
	if err != nil {
		fatalf("create archive: %v", err)
	}
	if err := writeArchive(f, *dir, list); err != nil {
		f.Close()
		fatalf("write archive: %v", err)
	}
	if err := f.Close(); err != nil {
		fatalf("close archive: %v", err)
	}

	af, err := os.Open(archivePath)
	if err != nil {
		fatalf("reopen archive: %v", err)
	}
	h := sha256.New()
	size, err := io.Copy(h, af)
	af.Close()
	if err != nil {
		fatalf("hash archive: %v", err)
	}
	digest := h.Sum(nil)
	// mygo.Updater verifies the Ed25519 signature over the archive's SHA-256 digest.
	sigBytes := ed25519.Sign(priv, digest)
	sig := base64.StdEncoding.EncodeToString(sigBytes)

	if pub := strings.TrimSpace(*pubKeyStr); pub != "" {
		pubBytes, err := base64.StdEncoding.DecodeString(pub)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			fatalf("invalid update public key")
		}
		if !ed25519.Verify(ed25519.PublicKey(pubBytes), digest, sigBytes) {
			fatalf("signature self-check failed: private key does not match public key")
		}
	}

	notes := ""
	if *notesFile != "" {
		nb, err := os.ReadFile(*notesFile)
		if err != nil {
			fatalf("read notes: %v", err)
		}
		notes = strings.TrimSpace(string(nb))
	}

	m := manifest{
		Version:   ver,
		Notes:     notes,
		Date:      time.Now().UTC().Format(time.RFC3339),
		URL:       fmt.Sprintf("https://github.com/%s/releases/download/%s%s/%s", *repo, *tagPrefix, ver, archiveName),
		Size:      size,
		Signature: sig,
	}
	manifestPath := filepath.Join(*outDir, "update-"+*target+".json")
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
	fmt.Printf("verified: %v\n", strings.TrimSpace(*pubKeyStr) != "")
}

// writeArchive matches github.com/egoist/mygo/internal/update.WriteArchive.
func writeArchive(w io.Writer, dir string, entries []string) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		err := filepath.WalkDir(filepath.Join(dir, entry), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			link := ""
			if info.Mode()&fs.ModeSymlink != 0 {
				if link, err = os.Readlink(p); err != nil {
					return err
				}
			}
			hdr, err := tar.FileInfoHeader(info, link)
			if err != nil {
				return err
			}
			hdr.Name = filepath.ToSlash(rel)
			if d.IsDir() {
				hdr.Name += "/"
			}
			hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				f, err := os.Open(p)
				if err != nil {
					return err
				}
				_, err = io.Copy(tw, f)
				f.Close()
				return err
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "cloudy-update-sign: "+format+"\n", args...)
	os.Exit(1)
}
