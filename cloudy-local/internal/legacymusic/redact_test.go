package music

import "testing"

// 见 REQ-007 AC-7.2：长凭据只留前 4 位，短的干脆不显示。
func TestRedact(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"short", "…"},
		{"12345678", "…"},
		{"123456789", "1234…"},
		{"Q_H_L_63k3abcdef", "Q_H_…"},
	}
	for _, c := range cases {
		if got := Redact(c.in); got != c.want {
			t.Errorf("Redact(%q) = %q, 想要 %q", c.in, got, c.want)
		}
	}
}

// 脱敏后的结果不能泄露原串的尾部：尾部常常是关键字符。
func TestRedactDropsTail(t *testing.T) {
	const secret = "ABCDEFGHIJKL"
	got := Redact(secret)
	if got[len(got)-1:] == secret[len(secret)-1:] && len(got) > 2 {
		t.Fatalf("脱敏结果仍以原串尾字符结尾: %q", got)
	}
}
