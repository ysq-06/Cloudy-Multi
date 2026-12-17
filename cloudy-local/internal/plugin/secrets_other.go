//go:build !windows || mobile

package plugin

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
)

func deriveSecretKey(pluginID string) []byte {
	host, _ := os.Hostname()
	h := sha256.Sum256([]byte("cloudy-plugin-secret:" + host + ":" + pluginID))
	return h[:]
}

func protectSecretBytes(pluginID string, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(deriveSecretKey(pluginID))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, []byte(pluginID)), nil
}

func unprotectSecretBytes(pluginID string, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(deriveSecretKey(pluginID))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, errors.New("corrupt secret payload")
	}
	nonce := data[:gcm.NonceSize()]
	ciphertext := data[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, []byte(pluginID))
}
