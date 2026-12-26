//go:build !windows

package peer

import "os/exec"

func hide(*exec.Cmd)                  {}
func guard(*exec.Cmd) (func(), error) { return func() {}, nil }
