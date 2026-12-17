package plugin

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"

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

func hmacSha256Hex(key, msg string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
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

func hexEncode(s string) string {
	return hex.EncodeToString([]byte(s))
}

func hexDecode(s string) (string, error) {
	b, err := hex.DecodeString(strings.TrimSpace(s))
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

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	padding := bytes.Repeat([]byte{byte(pad)}, pad)
	return append(append([]byte(nil), data...), padding...)
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("crypto: invalid pkcs7 length")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("crypto: invalid pkcs7 padding")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("crypto: invalid pkcs7 byte")
		}
	}
	return data[:len(data)-pad], nil
}

func aesEncryptBase64(plain, key, iv, mode string) (string, error) {
	kb := []byte(key)
	if len(kb) != 16 && len(kb) != 24 && len(kb) != 32 {
		return "", errors.New("crypto: AES key must be 16, 24, or 32 bytes")
	}
	block, err := aes.NewCipher(kb)
	if err != nil {
		return "", err
	}
	padded := pkcs7Pad([]byte(plain), block.BlockSize())
	out := make([]byte, len(padded))
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "cbc":
		ivb := []byte(iv)
		if len(ivb) != block.BlockSize() {
			return "", errors.New("crypto: AES-CBC IV must be 16 bytes")
		}
		cipher.NewCBCEncrypter(block, ivb).CryptBlocks(out, padded)
	case "ecb":
		bs := block.BlockSize()
		for off := 0; off < len(padded); off += bs {
			block.Encrypt(out[off:off+bs], padded[off:off+bs])
		}
	default:
		return "", errors.New("crypto: unsupported AES mode " + mode)
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

func aesDecryptBase64(cipherB64, key, iv, mode string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cipherB64))
	if err != nil {
		return "", err
	}
	kb := []byte(key)
	if len(kb) != 16 && len(kb) != 24 && len(kb) != 32 {
		return "", errors.New("crypto: AES key must be 16, 24, or 32 bytes")
	}
	block, err := aes.NewCipher(kb)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%block.BlockSize() != 0 {
		return "", errors.New("crypto: invalid ciphertext length")
	}
	out := make([]byte, len(raw))
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "cbc":
		ivb := []byte(iv)
		if len(ivb) != block.BlockSize() {
			return "", errors.New("crypto: AES-CBC IV must be 16 bytes")
		}
		cipher.NewCBCDecrypter(block, ivb).CryptBlocks(out, raw)
	case "ecb":
		bs := block.BlockSize()
		for off := 0; off < len(raw); off += bs {
			block.Decrypt(out[off:off+bs], raw[off:off+bs])
		}
	default:
		return "", errors.New("crypto: unsupported AES mode " + mode)
	}
	unpadded, err := pkcs7Unpad(out, block.BlockSize())
	if err != nil {
		return "", err
	}
	return string(unpadded), nil
}

func zlibInflateBase64(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", err
	}
	r, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, maxHTTPBodyBytes))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func gzipDecompressBase64(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", err
	}
	r, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, maxHTTPBodyBytes))
	if err != nil {
		return "", err
	}
	return string(out), nil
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
