package ui

import "testing"

func TestPaceHighRefreshDoesNotOvershoot(t *testing.T) {
	cases := []struct {
		hz, fps   float32
		wantEvery int
		wantMax   float32
	}{
		{60, 60, 1, 60},
		{59.94, 30, 2, 30},
		{120, 60, 2, 60},
		{144, 60, 3, 60},
		{165, 60, 3, 60},
		{170, 60, 3, 60},
		{180, 60, 3, 60},
		{240, 60, 4, 60},
		{240, 30, 8, 30},
	}
	for _, tc := range cases {
		h := &headless{hz: tc.hz}
		rt := &engine{host: h}
		rt.pace(tc.fps)
		if rt.paceEvery != tc.wantEvery {
			t.Errorf("hz=%v fps=%v: paceEvery=%d, want %d", tc.hz, tc.fps, rt.paceEvery, tc.wantEvery)
		}
		if rt.paceEvery > 1 && rt.paceRate > tc.wantMax+0.05 {
			t.Errorf("hz=%v fps=%v: paceRate=%v exceeds %v", tc.hz, tc.fps, rt.paceRate, tc.wantMax)
		}
	}
}
