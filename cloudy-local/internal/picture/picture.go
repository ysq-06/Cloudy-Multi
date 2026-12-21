package picture

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// userAgent is what pictures are fetched as.
const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15"

var httpClient = &http.Client{Timeout: 20 * time.Second}

func isPrivateOrLocalHost(host string) bool {
	if host == "" {
		return true
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".lan") || strings.HasSuffix(lower, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
	}
	return false
}

func skipsNetEaseSizeParam(host string) bool {
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	switch {
	case isPrivateOrLocalHost(lower):
		return true
	case lower == "qlogo.cn" || strings.HasSuffix(lower, ".qlogo.cn"):
		return true
	case lower == "hdslb.com" || strings.HasSuffix(lower, ".hdslb.com"):
		return true
	case lower == "biliimg.com" || strings.HasSuffix(lower, ".biliimg.com"):
		return true
	case lower == "bilivideo.com" || strings.HasSuffix(lower, ".bilivideo.com"):
		return true
	case lower == "kugou.com" || strings.HasSuffix(lower, ".kugou.com"):
		return true
	case lower == "kuwo.cn" || strings.HasSuffix(lower, ".kuwo.cn"):
		return true
	default:
		return false
	}
}

// Sized asks the image CDN for a picture of n×n pixels. A local cover is
// marked with the size wanted (LocalSize), which the cover cache makes it
// down to: a song's embedded cover is often thousands of pixels, decoded
// whole for a row's 40 (the local music stuttered, a viewer, 1.3.1).
func Sized(pic string, n int) string {
	if pic == "" {
		return ""
	}
	if !strings.HasPrefix(pic, "http://") && !strings.HasPrefix(pic, "https://") {
		if _, ok := localPath(pic); ok && n > 0 {
			return fmt.Sprintf("%s%s%d", pic, localSizeMark, n)
		}
		return pic
	}
	u, err := url.Parse(pic)
	if err != nil {
		return pic
	}
	host := u.Hostname()
	port := u.Port()
	localOrCustomPort := isPrivateOrLocalHost(host) || (port != "" && port != "80" && port != "443")
	if u.Scheme == "http" && !localOrCustomPort {
		u.Scheme = "https"
	}
	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if lowerHost == "y.qq.com" || lowerHost == "y.gtimg.cn" {
		s := u.String()
		if n >= 400 {
			s = strings.ReplaceAll(s, "T002R300x300M000", "T002R800x800M000")
			s = strings.ReplaceAll(s, "T002R500x500M000", "T002R800x800M000")
		}
		return s
	}
	if u.RawQuery != "" || localOrCustomPort || skipsNetEaseSizeParam(host) {
		return u.String()
	}
	return fmt.Sprintf("%s?param=%dy%d", u.String(), n, n)
}

// localSizeMark parts a local cover's path from the size Sized asked for,
// which no path holds.
const localSizeMark = "\x00px="

// LocalSize returns the local cover raw names and the size Sized asked
// for it at, or 0 when raw is no local cover of a size.
func LocalSize(raw string) (string, int) {
	path, size, ok := strings.Cut(raw, localSizeMark)
	if !ok {
		return raw, 0
	}
	n, _ := strconv.Atoi(size)
	return path, n
}

// Fetch returns what is at raw, a cover the image CDN serves or a local
// file, whole, whatever the size Sized asked for.
func Fetch(raw string) ([]byte, error) {
	return FetchLimited(raw, 0)
}

var errFetchTooLarge = errors.New("image exceeds byte limit")

// FetchLimited uses the same cover source as Fetch with an optional byte
// limit. A non-positive limit leaves the read unbounded.
func FetchLimited(raw string, limit int64) ([]byte, error) {
	raw, _ = LocalSize(raw)
	if path, ok := localPath(raw); ok {
		if limit <= 0 {
			return os.ReadFile(path)
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		return readImageBytes(file, limit)
	}
	req, err := http.NewRequest("GET", raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	if limit > 0 && res.ContentLength > limit {
		return nil, errFetchTooLarge
	}
	return readImageBytes(res.Body, limit)
}

func readImageBytes(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return io.ReadAll(r)
	}
	data, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) == limit {
		var extra [1]byte
		if _, err := io.ReadFull(r, extra[:]); err == nil {
			return nil, errFetchTooLarge
		} else if err != io.EOF {
			return nil, err
		}
	}
	return data, nil
}

// localPath returns the file raw names, if it names one rather than a
// picture on the image CDN.
func localPath(raw string) (string, bool) {
	if strings.HasPrefix(raw, "file://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", false
		}
		path := u.Path
		if runtime.GOOS == "windows" {
			path = strings.TrimPrefix(path, "/")
		}
		return filepath.FromSlash(path), true
	}
	if strings.Contains(raw, "://") {
		return "", false
	}
	return raw, filepath.IsAbs(raw)
}
