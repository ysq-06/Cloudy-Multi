package d3d11

import (
	"testing"
	"time"
)

func TestDisplayRefreshPeriodReasonable(t *testing.T) {
	p := displayRefreshPeriod()
	if p < time.Millisecond || p > time.Second/24 {
		t.Fatalf("displayRefreshPeriod() = %v, expected in [1ms, 41.67ms]", p)
	}
	t.Logf("measured display refresh period: %v (%.1f Hz)", p, float64(time.Second)/float64(p))
}
