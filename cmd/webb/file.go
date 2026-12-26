package main

import (
	"context"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

// standardInput and standardOutput are the names they have among files.
const standardInput, standardOutput = "-", "-"

// isFile reports whether an argument names a file and no address (docs/design/cli.md, A
// file). One that is written as a path is never an address.
func isFile(name string) (bool, error) {
	if name == standardInput {
		return true, nil
	}
	if strings.Contains(name, "://") {
		return false, nil
	}
	info, err := os.Stat(name)
	if err == nil && info.IsDir() {
		err = syscall.EISDIR
	}
	if err == nil {
		return true, nil
	}
	for _, begins := range []string{"/", "./", "../"} {
		if strings.HasPrefix(name, begins) {
			return false, failure.New(failure.InvalidRequest, "%s: %v", name, plainly(err))
		}
	}
	return false, nil
}

// A shelf reads files by their names, and all else as its reader does.
type shelf struct {
	*scrape.Reader
	files map[string]bool
}

func (s *shelf) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	if !s.files[at] {
		return s.Reader.Read(ctx, at, o)
	}
	in := os.Stdin
	if at != standardInput {
		file, err := os.Open(at)
		if err != nil {
			return nil, plainly(err)
		}
		defer file.Close()
		in = file
	}
	body, err := io.ReadAll(io.LimitReader(in, fetch.MaxBody+1))
	if err != nil {
		return nil, plainly(err)
	}
	if len(body) > fetch.MaxBody {
		return nil, failure.New(failure.TooLarge, "the file holds more than %d MB", fetch.MaxBody>>20)
	}
	return s.File(ctx, at, body, o)
}
