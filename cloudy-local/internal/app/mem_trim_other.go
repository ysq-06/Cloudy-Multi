//go:build !windows

package app

func workingSet() uint64       { return 0 }
func trimWorkingSetTo(uint64) bool { return false }
func trimProcessWorkingSet()       {}
