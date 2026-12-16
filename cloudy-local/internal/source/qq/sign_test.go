package qq

import "testing"

// 向量由 Python 版实现算出，两边必须一致，否则请求会被服务端拒。
// REQ-003 AC-3.5。
func TestSignMatchesReference(t *testing.T) {
	cases := []struct{ in, want string }{
		{"hello", "zzcfa14dde89n1iwax0l5rimr0qwjexceiov4daaee8d6"},
		{`{"a":1}`, "zzc7746109xq501htmv4ipz7c8owlxfpihjm1fd695c7"},
	}
	for _, c := range cases {
		if got := sign(c.in); got != c.want {
			t.Errorf("sign(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// 签名必须是确定性的：同样的输入第二次还是同一个值。
func TestSignDeterministic(t *testing.T) {
	in := `{"comm":{"ct":24}}`
	if sign(in) != sign(in) {
		t.Fatal("同一次输入出现了两个签名")
	}
}
