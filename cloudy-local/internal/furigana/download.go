package furigana

import (
	"archive/zip"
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
	var lastErr error
	for _, cand := range candidates {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if onProgress != nil {
			onProgress(cand.Label, 0, 0)
		}
		tmp := destPath + ".tmp"
		_ = os.Remove(tmp)

		err := downloadOne(ctx, cand, tmp, onProgress)
		if err == nil {
			err = dictValidator(tmp)
		}
		if err == nil {
			if renameErr := replaceFile(tmp, destPath); renameErr != nil {
				err = renameErr
			}
		}
		if err != nil {
			_ = os.Remove(tmp)
			lastErr = fmt.Errorf("%s: %w", cand.Label, err)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}

		if err := dictLoader(destPath); err != nil {
			return "", err
		}
		return cand.ID, nil
	}
	if lastErr == nil {
		return "", errors.New("没有可用的词典下载源")
	}
	return "", lastErr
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

func downloadOne(ctx context.Context, src DictSource, dst string, onProgress func(string, int64, int64)) error {
	// Per-mirror connect/response header timeout while allowing the download body
	// to run until ctx cancels or stalls cleanly.
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, src.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Cloudy-Multi/1.0")

	type respRes struct {
		res *http.Response
		err error
	}
	ch := make(chan respRes, 1)
	go func() {
		r, e := downloadHTTPClient.Do(req)
		ch <- respRes{r, e}
	}()

	var res *http.Response
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(15 * time.Second):
		cancel()
		return errors.New("连接镜像超时")
	case got := <-ch:
		if got.err != nil {
			return got.err
		}
		res = got.res
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	ct := strings.ToLower(res.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") {
		return errors.New("返回了 HTML 页面而非词典文件")
	}

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	total := res.ContentLength
	buf := make([]byte, 64*1024)
	var downloaded int64
	lastReport := time.Now()
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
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

func replaceFile(src, dst string) error {
	_ = os.Remove(dst)
	return os.Rename(src, dst)
}
