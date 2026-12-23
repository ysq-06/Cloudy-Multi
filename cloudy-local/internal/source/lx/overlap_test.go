package lx

import "testing"

func TestExtractAPIHostsAndCheckOverlap(t *testing.T) {
	existing := []Entry{
		{
			ID:     "lx-a",
			Name:   "栖弦",
			Script: `request("https://api.vkeys.cn/a"); request("https://oiapi.net/b"); request("https://music.163.com/c");`,
		},
	}
	hosts := ExtractAPIHosts(existing[0])
	if len(hosts) != 2 || hosts[0] != "api.vkeys.cn" || hosts[1] != "oiapi.net" {
		t.Fatalf("unexpected extracted hosts: %v", hosts)
	}

	dup := Entry{ID: "lx-dup", Name: "栖弦副本", Script: existing[0].Script}
	if rep := CheckOverlap(dup, existing); rep.ExactMatchName != "栖弦" {
		t.Fatalf("expected exact match 栖弦, got %+v", rep)
	}

	partial := Entry{
		ID:     "lx-b",
		Name:   "Dialen",
		Script: `request("https://api.vkeys.cn/x"); request("https://yy.kxwa.top/y");`,
	}
	rep := CheckOverlap(partial, existing)
	if rep.ExactMatchName != "" || rep.TotalHosts != 2 || rep.BestMatchName != "栖弦" || rep.BestMatchCount != 1 {
		t.Fatalf("unexpected overlap report: %+v", rep)
	}
}
