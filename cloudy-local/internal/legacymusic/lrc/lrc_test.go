package lrc

import (
	"testing"
	"time"
)

// REQ-010 AC-10.1：四种时间精度都要认，毫秒按位数补齐。
func TestParseTimePrecision(t *testing.T) {
	cases := []struct {
		line string
		want time.Duration
	}{
		{"[00:01]甲", 1 * time.Second},
		{"[00:01.5]乙", 1500 * time.Millisecond},
		{"[00:01.25]丙", 1250 * time.Millisecond},
		{"[00:01.125]丁", 1125 * time.Millisecond},
		{"[01:02:05]戊", 62*time.Second + 50*time.Millisecond}, // 冒号毫秒，两位=厘秒
	}
	for _, c := range cases {
		got, err := Parse(c.line)
		if err != nil {
			t.Fatalf("%s: %v", c.line, err)
		}
		if len(got.Lines) != 1 {
			t.Fatalf("%s: 想要 1 行，得到 %d", c.line, len(got.Lines))
		}
		if got.Lines[0].At != c.want {
			t.Errorf("%s: 想要 %v，得到 %v", c.line, c.want, got.Lines[0].At)
		}
	}
}

// AC-10.2：一行多个时间标签展开成多条。
func TestParseMultipleStamps(t *testing.T) {
	got, _ := Parse("[00:10.00][01:20.00]副歌")
	if len(got.Lines) != 2 {
		t.Fatalf("想要 2 行，得到 %d", len(got.Lines))
	}
	if got.Lines[0].At != 10*time.Second || got.Lines[1].At != 80*time.Second {
		t.Errorf("时间不对：%v", got.Lines)
	}
	if got.Lines[0].Text != "副歌" || got.Lines[1].Text != "副歌" {
		t.Errorf("文本不对：%v", got.Lines)
	}
}

// AC-10.3：offset 作用于全文。
func TestParseOffset(t *testing.T) {
	got, _ := Parse("[offset:-500]\n[00:10.00]甲\n[00:20.00]乙")
	if got.Lines[0].At != 9500*time.Millisecond || got.Lines[1].At != 19500*time.Millisecond {
		t.Errorf("offset 没生效：%v", got.Lines)
	}
	// 提前到负数时截到 0，不能出现负时间轴。
	got2, _ := Parse("[offset:-30000]\n[00:01.00]甲")
	if got2.Lines[0].At != 0 {
		t.Errorf("负时间应截到 0，得到 %v", got2.Lines[0].At)
	}
}

// AC-10.4：乱序输入按时间升序输出。
func TestParseSorts(t *testing.T) {
	got, _ := Parse("[00:30.00]丙\n[00:10.00]甲\n[00:20.00]乙")
	want := []string{"甲", "乙", "丙"}
	for i, w := range want {
		if got.Lines[i].Text != w {
			t.Fatalf("第 %d 行想要 %q，得到 %q", i, w, got.Lines[i].Text)
		}
	}
}

// AC-10.5：元信息不产生行。
func TestParseIgnoresMetadata(t *testing.T) {
	got, _ := Parse("[ti:晴天]\n[ar:周杰伦]\n[al:叶惠美]\n[by:]\n[00:01.00]甲")
	if len(got.Lines) != 1 {
		t.Fatalf("想要 1 行，得到 %d：%v", len(got.Lines), got.Lines)
	}
	if got.Lines[0].Text != "甲" {
		t.Errorf("文本不对：%q", got.Lines[0].Text)
	}
}

// AC-10.6：空行不产生行；没有时间标签时返回空结构。
func TestParseEmptyAndUntimed(t *testing.T) {
	got, err := Parse("")
	if err != nil || len(got.Lines) != 0 {
		t.Fatalf("空输入应得到 0 行，得到 %d（err=%v）", len(got.Lines), err)
	}
	got, err = Parse("纯音乐，请欣赏")
	if err != nil || len(got.Lines) != 0 {
		t.Fatalf("无时间标签应得到 0 行，得到 %d（err=%v）", len(got.Lines), err)
	}
	got, _ = Parse("[00:01.00]\n[00:02.00]甲")
	if len(got.Lines) != 1 || got.Lines[0].Text != "甲" {
		t.Fatalf("空文本行不该产生行：%v", got.Lines)
	}
}

// REQ-011：翻译按时间并入同一行。
func TestAttachTranslation(t *testing.T) {
	main, _ := Parse("[00:10.00]甲\n[00:20.00]乙\n[00:30.00]丙")
	AttachTranslation(main, "[00:10.00]A\n[00:20.00]B")
	if main.Lines[0].Trans != "A" || main.Lines[1].Trans != "B" {
		t.Errorf("翻译没并进去：%v", main.Lines)
	}
	if main.Lines[2].Trans != "" {
		t.Errorf("没有翻译的行应留空，得到 %q", main.Lines[2].Trans)
	}
	if len(main.Lines) != 3 {
		t.Errorf("翻译不该新增行，得到 %d 行", len(main.Lines))
	}
}

// AC-11.2 / AC-11.3：翻译对不上就丢，没有翻译就全空。
func TestAttachTranslationMismatch(t *testing.T) {
	main, _ := Parse("[00:10.00]甲")
	AttachTranslation(main, "[00:59.00]完全对不上")
	if main.Lines[0].Trans != "" {
		t.Errorf("对不上的翻译应丢弃，得到 %q", main.Lines[0].Trans)
	}
	AttachTranslation(main, "")
	if main.Lines[0].Trans != "" {
		t.Errorf("空翻译不该改动，得到 %q", main.Lines[0].Trans)
	}
}

func TestAttachTranslationWithDrift(t *testing.T) {
	main, _ := Parse("[00:10.00]사랑해\n[00:20.00]고마워\n")
	AttachTranslation(main, "[00:10.45]我爱你\n[00:19.20]谢谢你\n")
	if main.Lines[0].Trans != "我爱你" || main.Lines[1].Trans != "谢谢你" {
		t.Fatalf("drifted translations not attached: %+v", main.Lines)
	}
}
