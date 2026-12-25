package lyrics

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func encodeTestQRCHex(t *testing.T, plain string) string {
	t.Helper()
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write([]byte(plain)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := zbuf.Bytes()
	if rem := len(data) % 8; rem != 0 {
		data = append(data, make([]byte, 8-rem)...)
	}
	// Inverse of DecodeQRC: E(key3), D(key2), E(key1).
	newQRCDes(qrcKey3, true).transformBytes(data)
	newQRCDes(qrcKey2, false).transformBytes(data)
	newQRCDes(qrcKey1, true).transformBytes(data)
	return strings.ToUpper(hex.EncodeToString(data))
}

func TestIsHexEncodedAndDecodeQRCHex(t *testing.T) {
	if IsHexEncoded("W3RpOkFOR0VMXQ==") {
		t.Fatal("base64 must not be classified as hex")
	}
	if IsHexEncoded("01234567") {
		t.Fatal("short hex should be rejected")
	}
	sample := "<?xml version=\"1.0\" encoding=\"utf-8\"?><QrcInfos><LyricInfo LyricCount=\"1\"><Lyric_1 LyricType=\"1\" LyricContent=\"[1000,2000]He(1000,250)llo(1250,450) (1700,100)world(1800,1200)\"/></LyricInfo></QrcInfos>"
	encoded := encodeTestQRCHex(t, "\xef\xbb\xbf"+sample)
	if !IsHexEncoded(encoded) {
		t.Fatalf("expected valid hex QRC string")
	}
	rawBytes, _ := hex.DecodeString(encoded)
	orig := bytes.Clone(rawBytes)
	gotBytes, err := DecodeQRC(rawBytes)
	if err != nil {
		t.Fatalf("DecodeQRC failed: %v", err)
	}
	if !bytes.Equal(rawBytes, orig) {
		t.Fatal("DecodeQRC mutated caller buffer")
	}
	if string(gotBytes) != sample {
		t.Fatalf("unexpected decoded text: %q", string(gotBytes))
	}

	gotHex, err := DecodeQRCHex(encoded)
	if err != nil {
		t.Fatalf("DecodeQRCHex failed: %v", err)
	}
	lines := ParseQRC(gotHex)
	if len(lines) != 1 {
		t.Fatalf("want 1 line, got %d: %+v", len(lines), lines)
	}
	l := lines[0]
	if !l.Timed || l.Text != "Hello world" || l.At != time.Second || l.End != 3*time.Second {
		t.Fatalf("unexpected line: %+v", l)
	}
	if len(l.Words) != 3 || l.Words[1].Text != "llo " || l.Words[2].Text != "world" {
		t.Fatalf("unexpected words: %+v", l.Words)
	}
	if !Uneven(lines) {
		t.Fatalf("expected Uneven=true for QRC lines: %+v", lines)
	}
}

func TestDecodeQRCInvalidInputs(t *testing.T) {
	if _, err := DecodeQRC(nil); err == nil {
		t.Fatal("expected error for empty data")
	}
	if _, err := DecodeQRC([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error for unaligned ciphertext")
	}
	if _, err := DecodeQRCHex("zzzz"); err == nil {
		t.Fatal("expected error for invalid hex")
	}
}

func TestParseQRCMalformedXMLOffsetAndRoman(t *testing.T) {
	// Contains raw '&' inside attribute value so strict XML fails and fallback runs.
	raw := `<QrcInfos><Lyric_1 LyricType="1" LyricContent="[offset:500]
[1000,1500]A(1000,200)&(1200,300)B(1500,1000)
[3000,500]   
[4000,800]C(4000,800)"/></QrcInfos>`
	lines := ParseQRC(raw)
	if len(lines) != 2 {
		t.Fatalf("want 2 non-empty lines, got %d: %+v", len(lines), lines)
	}
	if lines[0].Text != "A&B" || lines[0].At != 1500*time.Millisecond || lines[0].End != 3*time.Second {
		t.Fatalf("unexpected offset line[0]: %+v", lines[0])
	}
	if lines[0].Words[0].Start != 1500*time.Millisecond || lines[0].Words[2].End != 3*time.Second {
		t.Fatalf("unexpected word offset: %+v", lines[0].Words)
	}

	romaXML := `<QrcInfos><Lyric_1 LyricContent="[15670,2000]neon(15670,400) na(16070,400)
[20000,500]//
[21000,1000]an(21000,300)gel(21300,700)"/></QrcInfos>`
	romaLRC := ParseQRCRoman(romaXML)
	want := "[00:15.670]neon na\n[00:21.000]angel\n"
	if romaLRC != want {
		t.Fatalf("ParseQRCRoman = %q, want %q", romaLRC, want)
	}

	plainLRC := "[00:01.00]plain roma\n"
	if got := ParseQRCRoman(plainLRC); got != plainLRC {
		t.Fatalf("expected plain LRC passthrough, got %q", got)
	}
}
