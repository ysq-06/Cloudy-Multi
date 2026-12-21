//go:build !windows

package app

func (m *pluginBackdropManager) startD3D11ZeroCopyDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	return false
}

func (m *pluginBackdropManager) startNativeVideoDecoder(ent *pluginBackdropEntry, mediaPath string) bool {
	return false
}
