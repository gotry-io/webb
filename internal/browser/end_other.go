//go:build !linux

package browser

import "os/exec"

// endWithWebb does nothing: a browser ends by itself when nobody holds its pipe any more.
func endWithWebb(*exec.Cmd) {}
