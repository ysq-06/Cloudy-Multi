package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"netease-music-mygo/internal/netease"
)

const version = "1.05"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	net.DefaultResolver = buildDNSResolver(os.Getenv("CLOUDY_DNS_SERVERS"))
	configureSystemCerts()
	token := os.Getenv("CLOUDY_AUTH_TOKEN")
	if token == "" {
		return errors.New("CLOUDY_AUTH_TOKEN is required")
	}
	dir := os.Getenv("CLOUDY_DATA_DIR")
	if dir != "" {
		for _, key := range []string{"XDG_CONFIG_HOME", "HOME"} {
			if err := os.Setenv(key, dir); err != nil {
				return err
			}
		}
		netease.StartDiagLog(version)
	} else {
		dir = filepath.Join(os.TempDir(), "cloudy-mobile")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	s, err := newCoreState(dir)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: s.handler(token), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	addr := os.Getenv("CLOUDY_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("{\"port\":%d,\"version\":%q}\n", ln.Addr().(*net.TCPAddr).Port, version)
	s.start(ctx)
	done := make(chan error, 1)
	go func() { done <- server.Serve(ln) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(deadline)
	}
}

func configureSystemCerts() {
	pool := loadCertPoolFromPaths(
		"/apex/com.android.conscrypt/cacerts",
		"/system/etc/security/cacerts",
		"/etc/ssl/certs/ca-certificates.crt",
	)
	if pool == nil {
		return
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := base.Clone()
		if cloned.TLSClientConfig == nil {
			cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else {
			cloned.TLSClientConfig = cloned.TLSClientConfig.Clone()
		}
		cloned.TLSClientConfig.RootCAs = pool
		http.DefaultTransport = cloned
		http.DefaultClient.Transport = cloned
	}
}

func loadCertPoolFromPaths(paths ...string) *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	loaded := false
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			if raw, err := os.ReadFile(p); err == nil && pool.AppendCertsFromPEM(raw) {
				loaded = true
			}
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if raw, err := os.ReadFile(filepath.Join(p, entry.Name())); err == nil && pool.AppendCertsFromPEM(raw) {
				loaded = true
			}
		}
	}
	if !loaded {
		return nil
	}
	return pool
}

func parseDNSServers(raw string) []string {
	defaults := []string{"223.5.5.5:53", "119.29.29.29:53", "8.8.8.8:53"}
	seen := make(map[string]struct{})
	var out []string
	add := func(entry string) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return
		}
		if _, _, err := net.SplitHostPort(entry); err != nil {
			entry = net.JoinHostPort(strings.Trim(entry, "[]"), "53")
		}
		if _, exists := seen[entry]; exists {
			return
		}
		seen[entry] = struct{}{}
		out = append(out, entry)
	}
	for _, part := range strings.Split(raw, ",") {
		add(part)
	}
	for _, fallback := range defaults {
		add(fallback)
	}
	return out
}

func buildDNSResolver(raw string) *net.Resolver {
	servers := parseDNSServers(raw)
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var lastErr error
			for _, addr := range servers {
				conn, err := dialer.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr == nil {
				lastErr = errors.New("no DNS servers configured")
			}
			return nil, lastErr
		},
	}
}
