package plugin

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	// UpstreamReleasePublicKeyBase64 is the Ed25519 public key used by upstream nya-owo/cloudy
	// releases and official plugin repositories (`cloudy.sig` over raw ZIP archive bytes).
	UpstreamReleasePublicKeyBase64 = "F3Su/2E+0t0xrBajRl0Ial0MP4+CxMihdafm/ujNAZg="
	// UpstreamReleaseSignerID identifies UpstreamReleasePublicKeyBase64 in host provenance records.
	UpstreamReleaseSignerID = "nya-owo/cloudy"
)

var (
	// ErrInvalidSignature indicates an Ed25519 signature payload was malformed or failed verification.
	ErrInvalidSignature = errors.New("plugin install: Ed25519 signature verification failed")
	// ErrSignatureRequired indicates installation required a trusted publisher signature, which was missing or unverified.
	ErrSignatureRequired = errors.New("plugin install: publisher signature required")
)

// ParseEd25519PublicKey decodes a base64-encoded Ed25519 public key.
func ParseEd25519PublicKey(b64 string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(b64)
	if trimmed == "" {
		return nil, errors.New("plugin signature: empty public key")
	}
	raw, err := decodeBase64Flexible(trimmed)
	if err != nil {
		return nil, fmt.Errorf("plugin signature: decode public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("plugin signature: invalid public key length %d", len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

// DefaultTrustedPublicKeys returns a fresh map seeded with the host's known release public keys.
func DefaultTrustedPublicKeys() map[string]ed25519.PublicKey {
	out := make(map[string]ed25519.PublicKey, 1)
	if key, err := ParseEd25519PublicKey(UpstreamReleasePublicKeyBase64); err == nil {
		out[UpstreamReleaseSignerID] = key
	}
	return out
}

// VerifyEd25519Signature verifies sigText against raw bytes using trusted Ed25519 public keys.
//
// Supported sigText formats:
//   - raw base64 64-byte signature (e.g. upstream `cloudy.sig` sidecar files)
//   - "ed25519:<base64>"
//   - "<keyId>:<base64>"
func VerifyEd25519Signature(raw []byte, sigText string, trusted map[string]ed25519.PublicKey) (SignatureStatus, string, error) {
	trimmed := strings.TrimSpace(sigText)
	if trimmed == "" {
		return SignatureNone, "", nil
	}

	keyID, b64Sig := splitSignaturePayload(trimmed)
	if len(trusted) == 0 {
		return SignatureUnverified, "", nil
	}

	sigBytes, err := decodeBase64Flexible(b64Sig)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return SignatureInvalid, "", ErrInvalidSignature
	}

	if keyID != "" && !strings.EqualFold(keyID, "ed25519") {
		pub, ok := trusted[keyID]
		if !ok || len(pub) != ed25519.PublicKeySize {
			return SignatureInvalid, "", ErrInvalidSignature
		}
		if ed25519.Verify(pub, raw, sigBytes) {
			return SignatureVerified, keyID, nil
		}
		return SignatureInvalid, "", ErrInvalidSignature
	}

	for id, pub := range trusted {
		if len(pub) != ed25519.PublicKeySize {
			continue
		}
		if ed25519.Verify(pub, raw, sigBytes) {
			return SignatureVerified, id, nil
		}
	}
	return SignatureInvalid, "", ErrInvalidSignature
}

func splitSignaturePayload(sigText string) (keyID string, b64Sig string) {
	if idx := strings.IndexByte(sigText, ':'); idx > 0 {
		prefix := strings.TrimSpace(sigText[:idx])
		rest := strings.TrimSpace(sigText[idx+1:])
		if prefix != "" && rest != "" && !strings.ContainsAny(prefix, " \t\r\n") {
			return prefix, rest
		}
	}
	return "", strings.TrimSpace(sigText)
}

func decodeBase64Flexible(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}
