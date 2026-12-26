//go:build !windows

package folderpack

import "os/exec"

func prepareCommand(*exec.Cmd) {}
