package furigana

import (
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ikawaha/kagome-dict/dict"
)

// DictSource describes a selectable download mirror/origin for the IPA dictionary.
type DictSource struct {
	ID    string
	Label string
	URL   string
}

const OfficialDictURL = "https://raw.githubusercontent.com/ikawaha/kagome-dict/main/ipa/ipa.dict"

// DictSources lists the user-selectable download sources. "auto" prefers fast
// mirrors first and falls back to the official GitHub raw URL if mirrors fail.
var DictSources = []DictSource{
	{ID: "auto", Label: "自动（优先可用镜像）", URL: ""},
	{ID: "jsdelivr", Label: "jsDelivr 官方镜像", URL: "https://cdn.jsdelivr.net/gh/ikawaha/kagome-dict@main/ipa/ipa.dict"},
	{ID: "ghfast", Label: "ghfast.top 镜像", URL: "https://ghfast.top/" + OfficialDictURL},
	{ID: "ghproxy", Label: "gh-proxy.com 镜像", URL: "https://gh-proxy.com/" + OfficialDictURL},
	{ID: "github", Label: "GitHub 官方直连", URL: OfficialDictURL},
}

// downloadHTTPClient uses http.DefaultTransport so global proxy settings apply.
var downloadHTTPClient = &http.Client{Timeout: 0}

// dictValidator and dictLoader are overridden in unit tests to isolate disk/network.
var (
	dictValidator = validateDictZip
	dictLoader    = LoadFile
)

// NormalizeSource returns a valid source ID, defaulting to "auto".
func NormalizeSource(id string) string {
	for _, s := range DictSources {
		if s.ID == id {
			return id
		}
	}
	return "auto"
}

// SourceLabel returns the display label for sourceID.
func SourceLabel(id string) string {
	id = NormalizeSource(id)
	for _, s := range DictSources {
		if s.ID == id {
			return s.Label
		}
	}
	return DictSources[0].Label
}

// DownloadDict downloads the IPA dictionary to destPath using sourceID ("auto"
// tries mirrors before GitHub direct), validates the downloaded archive, and
// activates it via LoadFile.
func DownloadDict(ctx context.Context, destPath, sourceID string, onProgress func(sourceLabel string, downloaded, total int64)) (string, error) {
	if destPath == "" {
		return "", errors.New("未指定词典保存路径")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}

	candidates := candidatesForSource(NormalizeSource(sourceID))
	// Race only the first bytes. A single consumer owns the temp file,
	// validation, progress callbacks and activation.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	type attempt struct {
		src    DictSource
		res    *http.Response
		cancel context.CancelFunc
		err    error
	}
	ready := make(chan attempt)
	for _, src := range candidates {
		go func() {
			if src.ID == "github" && len(candidates) > 1 {
				select {
				case <-time.After(750 * time.Millisecond):
				case <-ctx.Done():
					return
				}
			}
			reqCtx, cancel := context.WithCancel(ctx)
			res, err := openDict(reqCtx, cancel, src)
			select {
			case ready <- attempt{src, res, cancel, err}:
			case <-ctx.Done():
				cancel()
				if res != nil {
					res.Body.Close()
				}
			}
		}()
	}
	var failures []error
	for range candidates {
		var a attempt
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case a = <-ready:
		}
		if a.err != nil {
			a.cancel()
			failures = append(failures, fmt.Errorf("%s: %w", a.src.Label, a.err))
			continue
		}
		if onProgress != nil {
			onProgress(a.src.Label, 0, a.res.ContentLength)
		}
		f, err := os.CreateTemp(filepath.Dir(destPath), ".ipa-*.tmp")
		if err != nil {
			a.cancel()
			a.res.Body.Close()
			return "", err
		}
		err = saveDict(a.res, a.cancel, a.src, f, onProgress)
		a.cancel()
		a.res.Body.Close()
		if err == nil {
			err = dictValidator(f.Name())
		}
		if ctx.Err() != nil {
			os.Remove(f.Name())
			return "", ctx.Err()
		}
		if err != nil {
			os.Remove(f.Name())
			failures = append(failures, fmt.Errorf("%s: %w", a.src.Label, err))
			continue
		}
		stop()
		if err := os.Rename(f.Name(), destPath); err != nil {
			os.Remove(f.Name())
			return "", err
		}
		if err := dictLoader(destPath); err != nil {
			return "", err
		}
		return a.src.ID, nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if len(failures) == 0 {
		return "", errors.New("没有可用的词典下载源")
	}
	return "", errors.Join(failures...)
}

func candidatesForSource(sourceID string) []DictSource {
	if sourceID != "auto" {
		for _, s := range DictSources {
			if s.ID == sourceID && s.URL != "" {
				return []DictSource{s}
			}
		}
	}
	var out []DictSource
	for _, s := range DictSources {
		if s.URL != "" {
			out = append(out, s)
		}
	}
	return out
}

func openDict(ctx context.Context, cancel context.CancelFunc, src DictSource) (*http.Response, error) {
	timer := time.AfterFunc(8*time.Second, cancel)
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi/1.0")
	res, err := downloadHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
		res.Body.Close()
		return nil, fmt.Errorf("词典响应无效 (HTTP %d)", res.StatusCode)
	}
	br := bufio.NewReader(res.Body)
	if _, err := br.Peek(4); err != nil {
		res.Body.Close()
		return nil, err
	}
	res.Body = struct {
		io.Reader
		io.Closer
	}{br, res.Body}
	return res, nil
}

func saveDict(res *http.Response, cancel context.CancelFunc, src DictSource, f *os.File, onProgress func(string, int64, int64)) error {
	idle := time.AfterFunc(8*time.Second, cancel)
	defer idle.Stop()
	defer f.Close()

	total := res.ContentLength
	buf := make([]byte, 64*1024)
	var downloaded int64
	lastReport := time.Now()
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			idle.Reset(8 * time.Second)
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			if onProgress != nil && (time.Since(lastReport) >= 120*time.Millisecond || readErr == io.EOF) {
				onProgress(src.Label, downloaded, total)
				lastReport = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if total > 0 && downloaded < total {
		return fmt.Errorf("下载不完整 (%d/%d)", downloaded, total)
	}
	return f.Close()
}

func validateDictZip(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("词典压缩包校验失败: %w", err)
	}
	defer zr.Close()
	if _, err := dict.Load(&zr.Reader, true); err != nil {
		return fmt.Errorf("词典格式校验失败: %w", err)
	}
	return nil
}
