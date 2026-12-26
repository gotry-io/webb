package session

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

// Files are the sessions of a command, each in a file that is its name. Pages that are read
// at the same time share what was renewed.
type Files struct {
	Clock clock.Clock

	mu   sync.Mutex
	held map[string]*State
}

// Load reads the session in a file.
func Load(name string, now time.Time) (*State, error) {
	text, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, failure.New(failure.Session, "there is no file %s; webb session login makes one", name)
	}
	if err != nil {
		return nil, err
	}
	s, err := Read(text, now)
	if err != nil {
		return nil, invalid("%s: %s; webb session import makes a session of what other tools write", name, failure.Of(err).Message)
	}
	return s, nil
}

// OpenSession begins the reading of a page with the session in a file.
func (f *Files) OpenSession(_ context.Context, name string) (*Visit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.held[name]
	if s == nil {
		var err error
		if s, err = Load(name, f.Clock.Now()); err != nil {
			return nil, err
		}
		if f.held == nil {
			f.held = map[string]*State{}
		}
		f.held[name] = s
	}
	return s.Visit(name, 0, f.Clock), nil
}

// KeepSession writes what a site changed of a session back to its file.
func (f *Files) KeepSession(_ context.Context, v *Visit) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := *f.held[v.Name]
	if err := next.Change(v.Changes(), f.Clock.Now()); err != nil {
		return err
	}
	if err := next.Save(v.Name); err != nil {
		return err
	}
	f.held[v.Name] = &next
	return nil
}

// Save writes a session to a file that only its user can read, in place of what was there.
func (s *State) Save(name string) error {
	text, err := s.Write()
	if err != nil {
		return err
	}
	// Where the name is a link, the file it leads to is replaced, and not the link.
	if to, err := filepath.EvalSymlinks(name); err == nil {
		name = to
	}
	file, err := os.CreateTemp(filepath.Dir(name), ".webb-session-*") // for its user only
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(append(text, '\n'))
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), name)
}
