package browser

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/chromedp/chromedp"
)

// What goes on in a page is told by the browser in the page's own words, such as what it
// asks for and sends, and those have no end of their own: one of a hundred MB is made by a
// line of script. chromedp keeps up to a thousand events that are not looked at yet.
const (
	wordy = 64 << 10  // bytes, after which a text in an event is cut
	long  = 256 << 10 // bytes of an event, over which it is left out
)

// launch is a browser of this machine as chromedp has it, which starts with the first use.
// ended is how its process ended, once the browser is stopped.
func launch(ctx context.Context, options ...chromedp.ExecAllocatorOption) (first context.Context, stop context.CancelFunc, ended func() string) {
	r := &relay{}
	root, end := chromedp.NewExecAllocator(ctx, append(options, chromedp.ModifyCmdFunc(r.join))...)
	// The options of a browser are applied when its process runs.
	first, shut := chromedp.NewContext(root, chromedp.WithBrowserOption(func(*chromedp.Browser) { r.close() }))
	return first, func() { shut(); end(); r.close() }, func() string {
		if r.cmd == nil || r.cmd.ProcessState == nil {
			return ""
		}
		return r.cmd.ProcessState.String()
	}
}

// A relay stands between a browser and chromedp, which takes in whatever it is told, and
// passes on what is no more than webb has use for.
type relay struct {
	cmd  *exec.Cmd // the browser's
	mu   sync.Mutex
	in   *os.File // where the browser writes, which is open here until it has it
	over bool     // it has it, or never will
}

func (r *relay) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.over = true
	r.in.Close()
}

// join puts the relay in the place of the pipe that the browser is to write to, its file
// descriptor 4. What is written there reaches the pipe through the relay.
func (r *relay) join(cmd *exec.Cmd) {
	endWithWebb(cmd)
	r.cmd = cmd
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		cmd.Err = context.Canceled
		return
	}
	const out = 4 - 3 // among ExtraFiles
	from, in, err := os.Pipe()
	if err != nil {
		cmd.Err = err
		return
	}
	// chromedp closes its own once the browser runs.
	syscall.ForkLock.RLock()
	fd, err := syscall.Dup(int(cmd.ExtraFiles[out].Fd()))
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		cmd.Err = errors.Join(err, from.Close(), in.Close())
		return
	}
	r.in, cmd.ExtraFiles[out] = in, in
	go pass(os.NewFile(uintptr(fd), "browser"), from)
}

// pass passes on what a browser says until one side ends: the answers to what it was asked,
// which are as long as webb had them be, and the events. Each ends with a zero.
func pass(to io.WriteCloser, from io.ReadCloser) {
	defer to.Close()
	defer from.Close()
	in := bufio.NewReaderSize(from, 64<<10)
	var e event
	for begun, answer := false, false; ; {
		part, err := in.ReadSlice(0)
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
		if !begun {
			answer, e = bytes.HasPrefix(part, []byte(`{"id":`)), event{text: e.text[:0]}
		}
		begun = err != nil
		if !answer {
			if e.add(part); begun || len(e.text) > long {
				continue
			}
			part = e.text
		}
		if _, err := to.Write(part); err != nil {
			return
		}
	}
}

// An event is what a browser tells by itself: JSON, whose texts are cut.
type event struct {
	text   []byte
	quoted bool // within a text
	length int  // of what there was of it
	cut    bool
	escape int // how many bytes of `\n` or `\u0000` are to come, or -1 when the next one says
}

func (e *event) add(part []byte) {
	for _, c := range part {
		if len(e.text) > long {
			return
		}
		switch {
		case e.escape == 0 && c == '"':
			e.quoted, e.length, e.cut = !e.quoted, -1, false
		case !e.quoted:
		case e.escape == 0:
			e.cut = e.length >= wordy
			if c == '\\' {
				e.escape = -1
			}
		case e.escape > 0:
			e.escape--
		case c == 'u':
			e.escape = 4
		default:
			e.escape = 0
		}
		if e.length++; !e.cut {
			e.text = append(e.text, c)
		}
	}
}
