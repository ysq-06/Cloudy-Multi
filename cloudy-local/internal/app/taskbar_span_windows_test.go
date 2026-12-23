package app

import "testing"

// A detached toolbar beside the tray must not swallow the gap after pinned apps.
func TestTaskbarStandaloneButtons(t *testing.T) {
	area := taskbarRect{681, 1104, 1729, 1152}
	buttons := []taskbarRect{{1660, 1112, 1692, 1144}, {1590, 1112, 1622, 1144}, {1626, 1112, 1658, 1144}}
	if got := clearTaskbarSpan(area, buttons, 10); got.Left != 681 || got.Right != 1580 {
		t.Fatalf("span: %+v", got)
	}
	if got := clearTaskbarSpan(area, []taskbarRect{area}, 10); !got.Empty() {
		t.Fatalf("fully occupied: %+v", got)
	}
}
