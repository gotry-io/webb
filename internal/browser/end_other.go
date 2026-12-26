//go:build !linux

package browser

import "os/exec"

// endWithWebb does nothing: a browser ends by itself when nobody holds its pipe any more,
// and has no pages to clear away before (by).
func endWithWebb(*exec.Cmd) {}
