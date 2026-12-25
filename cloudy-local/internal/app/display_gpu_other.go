//go:build !windows

package app

func queryPrimaryAdapter() displayAdapterInfo { return displayAdapterInfo{} }
