// Package changedetection turns what changedetection.io keeps into monitors for a file
// (docs/design/import.md). It reads a backup, which is somebody's file and may hold
// anything, and asks for nothing.
package changedetection

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/failure"
)

// The limits of what is read, in bytes as they come out of a zip.
const (
	maxWatches = 10_000
	maxGroups  = 1_000
	maxFile    = 10 << 20
	maxWhole   = 64 << 20  // of a file that holds everything
	maxRead    = 256 << 20 // of all files together
	maxListing = 64 << 20  // of the list of files that a zip has
)

// The files of a backup.
const (
	newForm = "changedetection.json" // the settings, with a folder for each watch and group
	oldForm = "url-watches.json"     // everything
)

// A Backup is what changedetection.io keeps, as far as monitors are made of it.
type Backup struct {
	requests, application, headers options // of the settings
	watches                        []*watch
	groups                         map[string]options
	// files are the headers that files in the data directory add, by the file.
	files map[string]map[string]string
	// Unread is what could not be read, each with the reason.
	Unread []string
}

// A watch is one of a backup.
type watch struct {
	options
	id      string
	restock options // its settings for prices and stock, nil when it has none
}

// The settings that are looked at. What else they hold, such as a password, tokens and
// keys, stays unread.
var (
	ofRequests    = []string{"time_between_check", "minutes_between_check", "time_schedule_limit", "proxy", "timeout"}
	ofApplication = []string{"all_paused", "all_muted", "notifications_paused", "empty_pages_are_a_change", "fetch_backend",
		"filter_failure_notification_threshold_attempts", "global_ignore_text", "global_subtractive_selectors",
		"history_snapshot_max_length", "ignore_status_codes", "notification_body", "notification_title", "notification_urls",
		"notification_errors_urls", "render_anchor_tag_content", "scheduler_timezone_default", "timezone", "webdriver_delay", "tags"}
)

func mistaken(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// Open reads a backup: the zip that changedetection.io makes, its data directory, or the
// file in which its earlier versions keep everything.
func Open(name string) (*Backup, error) {
	info, err := os.Stat(name)
	if err != nil {
		return nil, unopened(name, err)
	}
	if info.IsDir() {
		root, err := os.OpenRoot(name)
		if err != nil {
			return nil, unopened(name, err)
		}
		defer root.Close()
		files, err := directory(root)
		if err != nil {
			return nil, unopened(name, err)
		}
		return files.backup(name)
	}
	if !info.Mode().IsRegular() {
		return nil, mistaken("%s is neither a file nor a directory", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, unopened(name, err)
	}
	defer f.Close()
	begins := make([]byte, 64)
	n, err := f.ReadAt(begins, 0)
	if err != nil && err != io.EOF {
		return nil, unopened(name, err)
	}
	switch begins = bytes.TrimLeft(begins[:n], "\ufeff \t\r\n"); {
	case bytes.HasPrefix(begins, []byte("PK")):
		files, err := zipped(f, info.Size())
		if err != nil {
			return nil, mistaken("%s is a zip that cannot be read: %v", name, err)
		}
		return files.backup(name)
	case bytes.HasPrefix(begins, []byte("{")):
		files := &files{open: map[string]opener{oldForm: func() (io.ReadCloser, error) { return os.Open(name) }}, left: maxRead}
		return files.backup(name)
	}
	return nil, mistaken("%s is no backup of changedetection.io, which is a zip, nor the %s of an earlier version", name, oldForm)
}

func unopened(name string, err error) error {
	if why, ok := errors.AsType[*fs.PathError](err); ok {
		err = why.Err
	}
	return mistaken("%s: %v", name, err)
}

type opener func() (io.ReadCloser, error)

// files are those of a backup that are read, by the names they have in it.
type files struct {
	open map[string]opener
	left int64 // of what may still be read
}

// The files of a watch or a group, in a folder named by its identifier, and those beside
// the settings that hold headers.
var (
	ofOne     = regexp.MustCompile(`^([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})/(?:watch\.json|tag\.json|restock_diff\.json|headers\.txt)$`)
	ofHeaders = regexp.MustCompile(`^headers(?:-[^/]{1,200})?\.txt$`)
)

func (f *files) add(name string, open opener) error {
	if name != newForm && name != oldForm && !ofOne.MatchString(name) && !ofHeaders.MatchString(name) {
		return nil
	}
	if len(f.open) >= 4*(maxWatches+maxGroups) {
		return errors.New("it holds more watches than webb reads")
	}
	f.open[name] = open
	return nil
}

// frugal ends the reading of a zip's list of files, which has no other bound.
type frugal struct {
	io.ReaderAt
	left int
}

func (f *frugal) ReadAt(p []byte, at int64) (int, error) {
	if f.left -= len(p); f.left < 0 {
		return 0, errors.New("it has more files than webb reads")
	}
	return f.ReaderAt.ReadAt(p, at)
}

func zipped(f io.ReaderAt, size int64) (*files, error) {
	bounded := &frugal{f, maxListing}
	list, err := zip.NewReader(bounded, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) { // no path of it is used
		return nil, err
	}
	bounded.left = math.MaxInt // from here on, what comes out is counted
	out := &files{open: map[string]opener{}, left: maxRead}
	for _, one := range list.File {
		if err := out.add(one.Name, one.Open); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func directory(root *os.Root) (*files, error) {
	out := &files{open: map[string]opener{}, left: maxRead}
	all, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	for _, one := range all {
		names := []string{one.Name()}
		if one.IsDir() {
			names = nil
			for _, name := range []string{"watch.json", "tag.json", "restock_diff.json", "headers.txt"} {
				names = append(names, path.Join(one.Name(), name))
			}
		}
		for _, name := range names {
			if info, err := root.Stat(name); err != nil || !info.Mode().IsRegular() {
				continue
			}
			if err := out.add(name, func() (io.ReadCloser, error) { return root.Open(name) }); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// read reads a file up to a size.
func (f *files) read(name string, most int64) ([]byte, error) {
	from, err := f.open[name]()
	if err != nil {
		return nil, err
	}
	defer from.Close()
	text, err := io.ReadAll(io.LimitReader(from, min(most, f.left)+1))
	f.left -= int64(len(text))
	switch {
	case f.left < 0:
		return nil, fmt.Errorf("it holds more than %d MB", maxRead>>20)
	case err != nil:
		return nil, err
	case int64(len(text)) > most:
		return nil, fmt.Errorf("it is larger than %d MB", most>>20)
	}
	return bytes.TrimPrefix(text, []byte("\ufeff")), nil
}

// lenient reads JSON as other programs write it.
var lenient = json.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

func parse(text []byte, into any) error {
	if err := json.Unmarshal(text, into, lenient); err != nil {
		// What is wrong may repeat what the file holds.
		if _, ok := errors.AsType[*json.SemanticError](err); ok {
			return errors.New("it holds something else than was expected")
		}
		return errors.New("it is not valid JSON")
	}
	return nil
}

type raw = map[string]jsontext.Value

// chosen are the options with these names.
func chosen(from raw, names []string) options {
	out := options{}
	for _, name := range names {
		var value any
		if text, ok := from[name]; ok && parse(text, &value) == nil {
			out[name] = value
		}
	}
	return out
}

// backup reads the files. name is what the user calls them all.
func (f *files) backup(name string) (*Backup, error) {
	main := newForm
	if f.open[newForm] == nil {
		main = oldForm
	}
	if f.open[main] == nil {
		return nil, mistaken("%s is no backup of changedetection.io: it holds neither a %s nor a %s", name, newForm, oldForm)
	}
	text, err := f.read(main, maxWhole)
	if err != nil {
		return nil, mistaken("%s: %s: %v", name, main, err)
	}
	var whole struct {
		Watching raw `json:"watching"`
		Settings raw `json:"settings"`
	}
	if err := parse(text, &whole); err != nil {
		return nil, mistaken("%s: %s: %v", name, main, err)
	}
	if whole.Settings == nil {
		return nil, mistaken("%s is no backup of changedetection.io: it holds no settings", name)
	}
	if len(f.open) == 1 && whole.Watching == nil {
		return nil, mistaken("%s holds the settings and no watches, which are in folders beside it: give the whole backup, or the directory", name)
	}
	b := &Backup{groups: map[string]options{}, files: map[string]map[string]string{}}
	if err := b.settle(whole.Settings); err != nil {
		return nil, mistaken("%s: %s: %v", name, main, err)
	}
	if main == oldForm {
		for id, text := range whole.Watching {
			b.watch(id, text, nil)
		}
	} else if err := f.folders(b); err != nil {
		return nil, mistaken("%s: %v", name, err)
	}
	if len(b.watches) > maxWatches || len(b.groups) > maxGroups {
		return nil, mistaken("%s holds more than the %d watches or the %d groups that webb reads", name, maxWatches, maxGroups)
	}
	if len(b.watches)+len(b.Unread) == 0 {
		return nil, mistaken("%s holds no watches", name)
	}
	for file := range f.open {
		if !strings.HasSuffix(file, ".txt") {
			continue
		}
		if text, err := f.read(file, maxFile); err == nil {
			b.files[file] = headersOf(string(text))
		} else {
			b.unread("the headers in "+said(file), err)
		}
	}
	slices.Sort(b.Unread)
	slices.SortFunc(b.watches, func(x, y *watch) int {
		made, _ := x.number("date_created")
		later, _ := y.number("date_created")
		return cmp.Or(cmp.Compare(made, later), cmp.Compare(x.id, y.id))
	})
	return b, nil
}

// settle takes what is wanted of the settings.
func (b *Backup) settle(all raw) error {
	var requests, application raw
	for name, into := range map[string]*raw{"requests": &requests, "application": &application} {
		if text, ok := all[name]; ok {
			if err := parse(text, into); err != nil {
				return fmt.Errorf("settings.%s: %v", name, err)
			}
		}
	}
	b.requests, b.application = chosen(requests, ofRequests), chosen(application, ofApplication)
	b.headers = chosen(all, []string{"headers"}).object("headers")
	for id, group := range b.application.object("tags") {
		if group, ok := group.(map[string]any); ok {
			b.groups[id] = group
		}
	}
	delete(b.application, "tags")
	return nil
}

// folders reads the watches and groups that have one each.
func (f *files) folders(b *Backup) error {
	for _, name := range slices.Sorted(maps.Keys(f.open)) {
		id, file, _ := strings.Cut(name, "/")
		if file != "watch.json" && file != "tag.json" {
			continue
		}
		text, err := f.read(name, maxFile)
		if f.left < 0 {
			return err
		}
		if file == "tag.json" {
			var group options
			if err == nil {
				err = parse(text, &group)
			}
			if err == nil {
				b.groups[id] = group
			} else {
				b.unread("the group "+id, err)
			}
			continue
		}
		if err != nil {
			b.unread("the watch "+id, err)
			continue
		}
		var restock options
		if beside := id + "/restock_diff.json"; f.open[beside] != nil {
			var all options
			text, err := f.read(beside, maxFile)
			if err == nil {
				err = parse(text, &all)
			}
			if err != nil {
				b.unread("what the watch "+id+" looks for in prices and stock", err)
			}
			restock = all.object("restock_diff")
		}
		b.watch(id, text, restock)
	}
	return nil
}

func (b *Backup) unread(what string, err error) {
	b.Unread = append(b.Unread, said(what)+": "+err.Error())
}

// watch takes one of the watches. Those of earlier versions are given the options that
// the present one has.
func (b *Backup) watch(id string, text []byte, restock options) {
	w := &watch{id: id, restock: restock}
	if err := parse(text, &w.options); err != nil || w.options == nil {
		b.unread("the watch "+id, cmp.Or(err, errors.New("it is empty")))
		return
	}
	if filter := w.text("css_filter"); filter != "" && !w.set("include_filters") {
		w.options["include_filters"] = []any{filter}
	}
	if minutes, ok := w.number("minutes_between_check"); ok && minutes > 0 && !w.set("time_between_check") {
		w.options["time_between_check"] = map[string]any{"minutes": minutes}
	}
	if _, ok := w.options["time_between_check_use_default"]; !ok {
		own := interval(w.options)
		w.options["time_between_check_use_default"] = own == 0 || own == interval(b.requests)
	}
	if w.restock == nil {
		w.restock = w.object("restock_settings")
	}
	if w.restock == nil {
		w.restock = options{"in_stock_processing": "in_stock_only", "follow_price_changes": true}
		if !w.is("in_stock_only", true) {
			w.restock["in_stock_processing"] = "all_changes"
		}
	}
	b.watches = append(b.watches, w)
}

// headersOf reads the lines of a file with headers.
func headersOf(text string) map[string]string {
	out := map[string]string{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if name, value, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, "#") {
			out[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return out
}
