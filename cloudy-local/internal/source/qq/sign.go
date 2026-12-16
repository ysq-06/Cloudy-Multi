package qq

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// 签名用到的固定表，来自 QQ 音乐客户端的 zzc 签名。
// 见 docs/research/SOURCES.md：按 MIT 许可的 Rain120/qq-music-api 与
// GPL 的 L-1124/QQMusicApi 交叉核对过行为，代码为 Go 重写。
var (
	part1Indexes = []int{23, 14, 6, 36, 16, 7, 19}
	part2Indexes = []int{16, 1, 32, 12, 19, 27, 8, 5}
	scramble     = []byte{
		89, 39, 179, 150, 218, 82, 58, 252, 177, 52,
		186, 123, 120, 64, 242, 133, 143, 161, 121, 179,
	}
)

// sign 计算一次请求的 zzc 签名。
//
// REQ-003 AC-3.6：签名只能出现在这个文件里。调用方只当它是黑盒，
// 将来算法变了只改这里。
func sign(payload string) string {
	sum := sha1.Sum([]byte(payload))
	h := strings.ToUpper(hex.EncodeToString(sum[:]))

	var b strings.Builder
	b.Grow(64)
	b.WriteString("zzc")
	for _, i := range part1Indexes {
		b.WriteByte(h[i])
	}

	// 每个字节与 hash 的对应两字符做异或，再 base64 并去掉 / \ + =
	raw := make([]byte, len(scramble))
	for i, v := range scramble {
		var nib [1]byte
		if _, err := hex.Decode(nib[:], []byte(h[i*2:i*2+2])); err != nil {
			// h 一定是合法 hex，这里不可能发生；发生了就当作 0。
			nib[0] = 0
		}
		raw[i] = v ^ nib[0]
	}
	enc := base64.StdEncoding.EncodeToString(raw)
	enc = strings.NewReplacer("/", "", `\`, "", "+", "", "=", "").Replace(enc)
	b.WriteString(enc)

	for _, i := range part2Indexes {
		b.WriteByte(h[i])
	}
	return strings.ToLower(b.String())
}
