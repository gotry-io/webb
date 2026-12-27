package browser

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
// attended is whether a person sits at it. ended is how its process ended, once the browser is
// stopped.
func launch(ctx context.Context, attended bool, options ...chromedp.ExecAllocatorOption) (first context.Context, stop context.CancelFunc, ended func() string) {
	var browser *exec.Cmd
	files := temporary()
	root, end := chromedp.NewExecAllocator(ctx, append(options, chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
		browser = cmd
		endWithWebb(cmd)
		relay(cmd)
		if !attended {
			prefer(cmd)
		}
		if files != "" {
			// The second is what Chrome looks at on macOS.
			cmd.Env = append(cmd.Env, "TMPDIR="+files, "MAC_CHROMIUM_TMPDIR="+files)
		}
	}))...)
	first, shut := chromedp.NewContext(root)
	stop = func() {
		shut()
		end()
		if files != "" {
			os.RemoveAll(files)
		}
	}
	return first, stop, func() string {
		if browser == nil || browser.ProcessState == nil {
			return ""
		}
		return browser.ProcessState.String()
	}
}

// preferences are those of a browser at which nobody sits. It asks before it starts another
// program for a page, and nobody answers. But an address for a mail program (mailto:) it hands
// to that at once, and a window would come up on the machine that webb runs on. The list of
// addresses to block is meant for a company's administrator, and is followed in a profile too.
// A site that takes such addresses, which a profile can name, is no way: on macOS and Windows
// the browser forgets it when the system has another program for them.
const preferences = `{"policy": {"url_blocklist": ["mailto:*"]}}`

// prefer puts the preferences into the new profile that the browser is about to start with.
func prefer(cmd *exec.Cmd) {
	for _, arg := range cmd.Args {
		if profile, ok := strings.CutPrefix(arg, "--user-data-dir="); ok {
			at := filepath.Join(profile, "Default")
			if err := os.MkdirAll(at, 0o700); err != nil {
				cmd.Err = err
			} else if err := os.WriteFile(filepath.Join(at, "Preferences"), []byte(preferences), 0o600); err != nil {
				cmd.Err = err
			}
		}
	}
}

// temporary makes a directory for a browser's temporary files, which it does not remove when
// it is ended rather than closed. A socket is among them, and the path of one has 103
// characters at most, so the directory is not made below a long one. Where none can be made
// it is "", and the browser's files are left where everybody's are.
func temporary() string {
	where := os.TempDir()
	if len(where) > 32 {
		where = "/tmp"
	}
	files, err := os.MkdirTemp(where, "webb-")
	if err != nil {
		return ""
	}
	return files
}

// relay stands between a browser and chromedp, which takes in whatever it is told, and
// passes on what is no more than webb has use for: what the browser writes to its file
// descriptor 4 goes through a pipe of webb's before it reaches chromedp's.
func relay(cmd *exec.Cmd) {
	from, to, err := os.Pipe()
	if err != nil {
		cmd.Err = err
		return
	}
	// The files change places, so that chromedp closes the one the browser is given as it
	// would its own: once the browser has it, or never will.
	const out = 4 - 3 // among ExtraFiles
	*to, *cmd.ExtraFiles[out] = *cmd.ExtraFiles[out], *to
	go pass(to, from)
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
