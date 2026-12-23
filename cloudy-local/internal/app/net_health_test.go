package app

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"testing"
)

// The default transport pings a quiet HTTP/2 connection, so a dead one is
// dropped instead of failing every request until a restart (#545, #514).
func TestDefaultTransportPingsQuietConnections(t *testing.T) {
	tr := http.DefaultTransport.(*http.Transport)
	if tr.HTTP2 == nil || tr.HTTP2.SendPingTimeout <= 0 || tr.HTTP2.PingTimeout <= 0 {
		t.Fatalf("no health check: %+v", tr.HTTP2)
	}
}

// What kept the sign-in code away is said, not only "check the network".
func TestNetTroubleNamesTheCause(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("get: %w", &net.DNSError{Err: "no such host", Name: "music.163.com"}), "域名解析失败"},
		{fmt.Errorf("tls: %w", x509.UnknownAuthorityError{}), "证书校验失败，可能是代理或抓包软件"},
		{fmt.Errorf("get: %w", context.DeadlineExceeded), "连接超时"},
		{&net.OpError{Op: "dial", Err: fmt.Errorf("connection refused")}, "连不上服务器，可能是代理没开"},
		{fmt.Errorf(`plugin: Get "https://music.163.com": x509: certificate signed by unknown authority`), "证书校验失败，可能是代理或抓包软件"},
		{fmt.Errorf("something else"), ""},
	} {
		if got := netTrouble(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}
