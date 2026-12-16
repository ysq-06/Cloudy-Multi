package qq

import (
	"testing"
	"time"
)

func TestQQRequestSessionStopsUsingExpiredCredential(t *testing.T) {
	const synthetic = "uin=o123; qm_keyst=fixture-key"
	c := New(synthetic)
	if _, _, ok := c.credentials(); !ok {
		t.Fatal("legacy cookie without expiry cannot be used")
	}
	c.SetSession(Session{Cookie: synthetic, ExpiresAt: time.Now().Add(-time.Minute)})
	if c.requestCookie() != "" {
		t.Fatal("expired credential would be sent by a public request")
	}
	if _, _, ok := c.credentials(); ok {
		t.Fatal("expired credential would be sent by an authenticated request")
	}
	c.SetSession(Session{Cookie: synthetic, ExpiresAt: time.Now().Add(time.Hour)})
	if _, _, ok := c.credentials(); !ok {
		t.Fatal("replacement session cannot be used")
	}
}
