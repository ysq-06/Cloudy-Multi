package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"netease-music-mygo/internal/netease"
)

const version = "1.04"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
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
