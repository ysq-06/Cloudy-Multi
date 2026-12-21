package qq

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var signedMutationURL = "https://u6.y.qq.com/cgi-bin/musics.fcg"

// The request/response cipher and zzc signature below follow the MIT-licensed
// qmweb-sign implementation by Jixun Wu (Copyright (c) 2024 Jixun Wu).
// See QMWEB-SIGN-LICENSE.txt in this directory.
var (
	ag1RequestKey  = []byte{189, 48, 95, 16, 208, 255, 116, 182, 239, 84, 218, 184, 53, 181, 225, 207}
	ag1ResponseKey = []byte{122, 63, 140, 29, 94, 155, 47, 10, 108, 77, 126, 139, 31, 58, 92, 157, 14, 43, 111, 74, 129}
	zzcPart1       = []int{23, 14, 6, 36, 16, 40, 7, 19}
	zzcPart2       = []int{16, 1, 32, 12, 19, 27, 8, 5}
	zzcScramble    = []byte{89, 39, 179, 150, 218, 82, 58, 252, 177, 52, 186, 123, 120, 64, 242, 133, 143, 161, 121, 179}
)

func zzcSign(body []byte) string {
	sum := sha1.Sum(body)
	hash := hex.EncodeToString(sum[:])
	var part1, part2 strings.Builder
	for _, i := range zzcPart1 {
		if i >= 0 && i < len(hash) {
			part1.WriteByte(hash[i])
		}
	}
	for _, i := range zzcPart2 {
		part2.WriteByte(hash[i])
	}
	scrambled := make([]byte, len(zzcScramble))
	for i, value := range zzcScramble {
		n, _ := strconv.ParseUint(hash[i*2:i*2+2], 16, 8)
		scrambled[i] = value ^ byte(n)
	}
	middle := base64.StdEncoding.EncodeToString(scrambled)
	middle = strings.NewReplacer("/", "", "\\", "", "+", "", "=", "").Replace(middle)
	return strings.ToLower("zzc" + part1.String() + middle + part2.String())
}

// encodeAG1Request encrypts plain with AES-128-GCM (12-byte random IV prefixed)
// and Base64-encodes the resulting bytes as required by QQ Music's encoding=ag-1.
func encodeAG1Request(plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(ag1RequestKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return nil, fmt.Errorf("qq: 生成请求随机数失败：%w", err)
	}
	raw := append(iv, gcm.Seal(nil, iv, plain, nil)...)
	return []byte(base64.StdEncoding.EncodeToString(raw)), nil
}

func decodeAG1Request(encoded []byte) ([]byte, error) {
	encrypted, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return nil, fmt.Errorf("qq: ag-1 Base64 解码失败：%w", err)
	}
	block, err := aes.NewCipher(ag1RequestKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(encrypted) < gcm.NonceSize() {
		return nil, fmt.Errorf("qq: ag-1 请求长度无效")
	}
	iv, ciphertext := encrypted[:gcm.NonceSize()], encrypted[gcm.NonceSize():]
	return gcm.Open(nil, iv, ciphertext, nil)
}

func decodeAG1Response(encrypted []byte) []byte {
	plain := append([]byte(nil), encrypted...)
	for i := range plain {
		plain[i] ^= ag1ResponseKey[i%len(ag1ResponseKey)]
	}
	return plain
}

func encodeAG1Response(plain []byte) []byte {
	encrypted := append([]byte(nil), plain...)
	for i := range encrypted {
		encrypted[i] ^= ag1ResponseKey[i%len(ag1ResponseKey)]
	}
	return encrypted
}

func (c *Client) postSignedMutation(ctx context.Context, payload map[string]any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	encrypted, err := encodeAG1Request(body)
	if err != nil {
		return err
	}
	q := url.Values{}
	q.Set("_", strconv.FormatInt(time.Now().UnixMilli(), 10))
	q.Set("encoding", "ag-1")
	q.Set("sign", zzcSign(body))
	endpoint := signedMutationURL + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encrypted))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", userAgent)
	if cookie := c.requestCookie(); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	base := c.http()
	client := &http.Client{
		Transport: base.Transport,
		Timeout:   base.Timeout,
		Jar:       base.Jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("qq: 签名收藏接口 HTTP %d", res.StatusCode)
	}
	if err := json.Unmarshal(decodeAG1Response(raw), out); err != nil {
		return fmt.Errorf("qq: 收藏响应解码失败：%w", err)
	}
	return nil
}
