//go:build !windows

package app

type tbScanner struct{}

func startTaskbarScan(string, func(taskbarLayout)) *tbScanner { return nil }
func (*tbScanner) wake()                                      {}
func (*tbScanner) stop()                                      {}

func tbSetOwn(taskbarRect) {}
func tbOwn() taskbarRect   { return taskbarRect{} }
