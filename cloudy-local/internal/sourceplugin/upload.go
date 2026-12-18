package plugin

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/MoeForge/moejs"
)

const (
	maxUpload    = 1 << 30
	uploadHost   = "nosup-hz1.127.net"
	uploadBucket = "jd-musicrep-privatecloud-audio-public"
)

var (
	errUploadFile     = errors.New("invalid or changed upload file")
	errUploadTarget   = errors.New("upload destination or headers are not allowed")
	errUploadTransfer = errors.New("upload transfer failed")
)

// uploadFile is the song one cloud.upload call may send, open for that call.
type uploadFile struct {
	path     string
	progress func(sent, total int64)
	handle   string

	ctx     context.Context
	cancel  context.CancelFunc
	file    *os.File
	initial fs.FileInfo
	modern  bool

	mu          sync.Mutex
	workers     sync.WaitGroup
	closed      bool
	busy        atomic.Bool
	digest      string
	posted      bool
	transferred bool
}

func (u *uploadFile) open(ctx context.Context) error {
	initial, err := os.Lstat(u.path)
	if err != nil || !initial.Mode().IsRegular() {
		return errUploadFile
	}
	if u.modern {
		switch strings.ToLower(filepath.Ext(u.path)) {
		case ".mp3", ".flac", ".m4a", ".ogg", ".wav", ".ape", ".aac", ".wma":
		default:
			return errUploadFile
		}
		if initial.Size() <= 0 || initial.Size() > maxUpload {
			return errUploadFile
		}
	}
	file, err := os.Open(u.path)
	if err != nil {
		return errUploadFile
	}
	u.file, u.initial = file, initial
	if !u.unchanged() {
		file.Close()
		return errUploadFile
	}
	u.ctx, u.cancel = context.WithCancel(ctx)
	return nil
}

func (u *uploadFile) unchanged() bool {
	current, err := u.file.Stat()
	return err == nil && os.SameFile(u.initial, current) && u.initial.Size() == current.Size() &&
		u.initial.ModTime().Equal(current.ModTime())
}

func (u *uploadFile) close() {
	u.mu.Lock()
	u.closed = true
	u.cancel()
	u.mu.Unlock()
	u.workers.Wait()
	u.file.Close()
}

func (u *uploadFile) begin() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed || u.ctx.Err() != nil || !u.busy.CompareAndSwap(false, true) {
		return false
	}
	u.workers.Add(1)
	return true
}

func (u *uploadFile) report(sent int64) {
	if u.progress != nil && u.ctx.Err() == nil {
		u.progress(sent, u.initial.Size())
	}
}

type uploadInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	MD5  string `json:"md5"`
}

func (u *uploadFile) info() (any, error) {
	if u.digest == "" {
		r := &uploadReader{ctx: u.ctx, r: io.NewSectionReader(u.file, 0, u.initial.Size()), digest: md5.New()}
		if _, err := io.Copy(io.Discard, r); err != nil || r.sent != u.initial.Size() || !u.unchanged() {
			return nil, errUploadFile
		}
		u.digest = hex.EncodeToString(r.digest.Sum(nil))
	}
	return uploadInfo{Name: filepath.Base(u.path), Size: u.initial.Size(), MD5: u.digest}, nil
}

type uploadOptions struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}

func uploadTarget(network []string, options uploadOptions, digest string) (*url.URL, http.Header, error) {
	target, err := url.Parse(options.URL)
	if err != nil || target.Scheme != "https" || target.User != nil || target.Fragment != "" ||
		(target.Host != uploadHost && target.Host != uploadHost+":443") {
		return nil, nil, errUploadTarget
	}
	// File upload requires a specific permission even when fetch has a wildcard.
	allowed := false
	for _, host := range network {
		if strings.EqualFold(host, target.Hostname()) {
			allowed = true
			break
		}
	}
	key, bucketOK := strings.CutPrefix(target.Path, "/"+uploadBucket+"/")
	query, err := url.ParseQuery(target.RawQuery)
	if !allowed || !bucketOK || key == "" || strings.ContainsAny(key, "\\%\x00\r\n") ||
		err != nil || len(query) != 3 || len(query["offset"]) != 1 || query.Get("offset") != "0" ||
		len(query["complete"]) != 1 || query.Get("complete") != "true" ||
		len(query["version"]) != 1 || query.Get("version") != "1.0" {
		return nil, nil, errUploadTarget
	}
	for _, segment := range strings.Split(key, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return nil, nil, errUploadTarget
		}
	}
	headers := make(http.Header, 3)
	for name, value := range options.Headers {
		name = http.CanonicalHeaderKey(name)
		if headers.Get(name) != "" {
			return nil, nil, errUploadTarget
		}
		switch name {
		case "X-Nos-Token":
			if value == "" {
				return nil, nil, errUploadTarget
			}
		case "Content-Md5":
			if value != digest {
				return nil, nil, errUploadTarget
			}
		case "Content-Type":
			if value != "audio/mpeg" {
				return nil, nil, errUploadTarget
			}
		default:
			return nil, nil, errUploadTarget
		}
		headers.Set(name, value)
	}
	if len(headers) != 3 {
		return nil, nil, errUploadTarget
	}
	return target, headers, nil
}

type uploadReader struct {
	ctx      context.Context
	r        *io.SectionReader
	digest   hash.Hash
	progress func(int64)
	stall    *time.Timer // ends a post that stops reading the file
	sent     int64
	reported int64
	mu       sync.Mutex
	finished bool
}

func (r *uploadReader) Read(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finished {
		return 0, io.EOF
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(b)
	r.digest.Write(b[:n])
	r.sent += int64(n)
	if r.stall != nil {
		r.stall.Reset(uploadStall)
	}
	if n != 0 && r.progress != nil && (r.sent-r.reported >= 256<<10 || r.sent == r.r.Size()) {
		r.reported = r.sent
		r.progress(r.sent)
	}
	return n, err
}

// uploadStall is how long a transfer may go without reading the file, the
// wait for the reply after the last bytes included.
const uploadStall = time.Minute

// uploadTransport sends the file. A bare round trip follows no redirect,
// sends no cookies and uses no proxy.
var uploadTransport http.RoundTripper = &http.Transport{
	DialContext: (&net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			target, err := netip.ParseAddrPort(address)
			if err != nil {
				return errUploadTarget
			}
			ip := target.Addr().Unmap()
			if target.Port() != 443 || !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return errUploadTarget
			}
			return nil
		},
	}).DialContext,
	TLSHandshakeTimeout: 10 * time.Second,
	DisableKeepAlives:   true,
	DisableCompression:  true,
}

func (u *uploadFile) post(network []string, options uploadOptions) (any, error) {
	if u.posted || u.digest == "" {
		return nil, errUploadTransfer
	}
	if options.Method == "" {
		options.Method = http.MethodPost
	}
	if options.Method != http.MethodPost && options.Method != http.MethodPut {
		return nil, errUploadTarget
	}
	target, headers, err := uploadTarget(network, options, u.digest)
	if err != nil {
		return nil, err
	}
	if !u.unchanged() {
		return nil, errUploadFile
	}
	u.posted = true
	ctx, cancel := context.WithCancel(u.ctx)
	defer cancel()
	stall := time.AfterFunc(uploadStall, cancel)
	defer stall.Stop()
	reader := &uploadReader{ctx: ctx, r: io.NewSectionReader(u.file, 0, u.initial.Size()), digest: md5.New(), progress: u.report, stall: stall}
	req, err := http.NewRequestWithContext(ctx, options.Method, target.String(), reader)
	if err != nil {
		return nil, errUploadTarget
	}
	req.Header = headers
	req.ContentLength = u.initial.Size()
	res, err := uploadTransport.RoundTrip(req)
	// A server can reply before reading the whole file. Seal the reader before
	// checking the byte count so the transport cannot continue reading the file.
	reader.mu.Lock()
	reader.finished = true
	reader.mu.Unlock()
	if err != nil {
		return nil, errUploadTransfer
	}
	res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return map[string]int{"status": res.StatusCode}, nil
	}
	if reader.sent != u.initial.Size() || hex.EncodeToString(reader.digest.Sum(nil)) != u.digest || !u.unchanged() {
		return nil, errUploadFile
	}
	u.transferred = true
	return map[string]int{"status": res.StatusCode}, nil
}

func (p *Plugin) uploadService(v *vm, post bool) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, a []moejs.Value) (moejs.Value, error) {
		u := v.uploads[moejs.Arg(a, 0).String()]
		if u == nil || !u.modern {
			return moejs.Undefined(), fs.ErrPermission
		}
		var options uploadOptions
		if post {
			if err := v.rt.ToGoInto(moejs.Arg(a, 1), &options); err != nil {
				return moejs.Undefined(), errUploadTarget
			}
		}
		if !u.begin() {
			return moejs.Undefined(), fs.ErrPermission
		}
		promise, settle := v.loop.NewPromise()
		go func() {
			defer u.workers.Done()
			var out any
			var err error
			if post {
				out, err = u.post(p.manifest.Permissions.Network, options)
			} else {
				out, err = u.info()
			}
			u.busy.Store(false)
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				if err != nil {
					return moejs.Undefined(), err
				}
				return rt.FromGo(out)
			})
		}()
		return promise, nil
	}
}
