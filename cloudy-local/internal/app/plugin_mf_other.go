//go:build !windows

package app

import (
	"fmt"
	"image"
)

func (m *pluginBackdropManager) startD3D11ZeroCopyDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	return false
}

func (m *pluginBackdropManager) startNativeVideoDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	return false
}

func decodeVideoFirstFrameNative(path string, maxW, maxH int) (image.Image, int, int, error) {
	return nil, 0, 0, fmt.Errorf("native video frame extraction unavailable on this platform")
}
