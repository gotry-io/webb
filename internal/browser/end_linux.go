package browser

import (
	"os/exec"
	"syscall"
)

// endWithWebb has the system end a browser when webb is killed, and cannot do it any more.
func endWithWebb(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
