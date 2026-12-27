//go:build !windows

package sysinfo

func measure() (uint64, uint64, int, bool) { return 0, 0, 0, false }
func capEngine(int) error                  { return nil }
