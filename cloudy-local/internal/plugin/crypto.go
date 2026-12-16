package plugin

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"

	"netease-music-mygo/internal/lyrics"
)

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func base64Decode(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func xorBase64(plain, key string) string {
	if key == "" {
		return base64Encode(plain)
	}
	in := []byte(plain)
	k := []byte(key)
	out := make([]byte, len(in))
	for i := range in {
		out[i] = in[i] ^ k[i%len(k)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func randomHex(n int) string {
	if n <= 0 {
		n = 16
	}
	if n > 1024 {
		n = 1024
	}
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func decodeKRC(raw string) (string, error) {
	return lyrics.DecodeKRC(raw)
}
