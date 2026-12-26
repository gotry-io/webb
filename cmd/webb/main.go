// Command webb reads web pages, once or continuously (docs/design/cli.md).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// version is set by a release's build.
var version = ""

// The exit statuses.
const (
	done     = 0
	failed   = 1 // something could not be read
	mistaken = 2 // the command was not understood
)

// A command is one of webb's commands.
type command struct {
	name    string // one word, or two
	args    string
	summary string
	run     func(ctx context.Context, c *call) error
}

var commands = []command{
	{"scrape", "<url or file>...", "Read pages, and files", scrapePages},
	{"crawl", "<url>", "Read a site", crawlSite},
	{"map", "<url>", "List a site's addresses", mapSite},
	{"session login", "<url>...", "Log in once, in a window, to read pages behind a login", logIn},
	{"session import", "<file> <url>...", "Take a login from a file of a browser or another tool", importSession},
	{"session set", "<name> <file>", "Give a server a login under a name", setSession},
	{"session list", "", "List the logins of a server", listSessions},
	{"session delete", "<name>...", "Delete logins from a server", deleteSessions},
	{"monitor add", "<name> <url>...", "Watch pages, or a site", addMonitor},
	{"monitor list", "", "List the monitors", listMonitors},
	{"monitor show", "<name>...", "Show monitors, their pages or their checks", showMonitors},
	{"monitor check", "<name>...", "Check now, and say what was found", checkMonitors},
	{"monitor pause", "<name>...", "Stop checking for a while", pauseMonitors},
	{"monitor resume", "<name>...", "Check on schedule again", resumeMonitors},
	{"monitor delete", "<name>...", "Delete monitors with all they hold", deleteMonitors},
	{"monitor apply", "<file>...", "Write the monitors of files", applyFiles},
	{"changes", "[<name>]", "Show what changed, and follow it", showChanges},
	{"destination list", "", "List where a server's monitors can send changes", listDestinations},
	{"destination test", "<name>...", "Send a test message", testDestinations},
	{"import changedetection", "<file>", "Print a backup of changedetection.io as monitors", importChangedetection},
	{"serve", "", "Run the server", serve},
	{"backup", "<file>", "Copy a server's data, also while it runs", backUp},
	{"mcp", "", "Give an AI assistant webb as a tool", answerAssistant},
	{"version", "", "Print the version", func(_ context.Context, c *call) error {
		if _, err := c.parse(0, 0); err != nil {
			return err
		}
		_, err := fmt.Fprintln(c.out, "webb "+release())
		return err
	}},
}

// A call is one command being run.
type call struct {
	command
	flags    *flag.FlagSet
	args     []string
	out, err io.Writer
	environ  []string // as os.Environ gives it
}

// env is a variable of the environment, empty when it is not set.
func (c *call) env(name string) string {
	for _, entry := range c.environ {
		if value, ok := strings.CutPrefix(entry, name+"="); ok {
			return value
		}
	}
	return ""
}

// A usageError is a command that was not understood.
type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

// errReported is a failure that was already told, and errMistaken a mistake that was.
var (
	errReported = errors.New("reported")
	errMistaken = errors.New("mistaken")
)

func main() {
	ends := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // as nohup has it
		ends = append(ends, syscall.SIGHUP)
	}
	ctx, stop := signal.NotifyContext(context.Background(), ends...)
	context.AfterFunc(ctx, stop) // a second one ends webb there and then
	// Whoever reads the output may leave, as head does. That ends a command too, and not in the
	// middle, where the browser's files would stay.
	signal.Ignore(syscall.SIGPIPE)
	os.Exit(run(ctx, os.Args[1:], outlet{os.Stdout, stop}, outlet{os.Stderr, stop}, os.Environ()))
}

// An outlet is an output that ends the command when nobody reads it any more.
type outlet struct {
	*os.File
	left func()
}

func (o outlet) Write(b []byte) (int, error) {
	n, err := o.File.Write(b)
	if errors.Is(err, syscall.EPIPE) {
		o.left()
	}
	return n, err
}

func run(ctx context.Context, args []string, out, errs io.Writer, environ []string) int {
	help := false
	asks := []string{"help", "--help", "-h"}
	if len(args) > 0 && slices.Contains(asks, args[0]) {
		help, args = true, args[1:]
	} else if len(args) == 1 && args[0] == "--version" {
		args = []string{"version"}
	}
	var group []command // those that begin with the first word
	for _, cmd := range commands {
		words := strings.Fields(cmd.name)
		if len(args) > 0 && args[0] == words[0] {
			group = append(group, cmd)
		}
		if len(args) < len(words) || !slices.Equal(args[:len(words)], words) {
			continue
		}
		c := &call{command: cmd, args: args[len(words):], out: out, err: errs, environ: environ, flags: flag.NewFlagSet(cmd.name, flag.ContinueOnError)}
		if help {
			c.args = []string{"--help"}
		}
		c.flags.SetOutput(io.Discard)
		err := cmd.run(ctx, c)
		switch wrong, _ := errors.AsType[usageError](err); {
		case err == nil:
			return done
		case errors.Is(err, flag.ErrHelp):
			c.help(out)
			return done
		case errors.Is(err, errReported), ctx.Err() != nil: // whoever ended it knows
			return failed
		case errors.Is(err, errMistaken):
			return mistaken
		case wrong.message != "":
			fmt.Fprintf(errs, "webb: %s\nRun \"webb help %s\" for its options.\n", wrong.message, cmd.name)
			return mistaken
		case failure.Is(err, failure.InvalidRequest):
			fmt.Fprintf(errs, "webb: %s\n", failure.Of(err).Message)
			return mistaken
		default:
			fmt.Fprintf(errs, "webb: %v\n", err)
			if tip := advice(err); tip != "" {
				fmt.Fprintln(errs, tip)
			}
			return failed
		}
	}
	if len(args) == 2 && group != nil && slices.Contains(asks, args[1]) {
		help, args = true, args[:1]
	}
	switch {
	case help && (len(args) == 0 || len(args) == 1 && group != nil):
		usage(out, group)
		return done
	case len(args) == 1 && group != nil:
		fmt.Fprintf(errs, "webb: %s needs one of these commands\n", args[0])
	case len(args) > 0:
		fmt.Fprintf(errs, "webb: there is no command %q\n", strings.Join(args[:min(len(args), 1+min(len(group), 1))], " "))
	}
	usage(errs, group)
	return mistaken
}

// usage lists commands, all of them when there is no group.
func usage(w io.Writer, group []command) {
	if group == nil {
		fmt.Fprint(w, "webb reads web pages.\n\n")
		group = commands
	}
	for _, c := range group {
		fmt.Fprintf(w, "  webb %-29s %s\n", strings.TrimSpace(c.name+" "+c.args), c.summary)
	}
	fmt.Fprint(w, "\nRun \"webb help <command>\" for a command's options.\n")
}

// parse reads the options, which may stand before or after the arguments, and returns
// the arguments: at least least and at most most of them.
func (c *call) parse(least, most int) ([]string, error) {
	var out []string
	args := c.args
	for {
		if err := c.flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageError{c.mistake(err.Error())}
		}
		if args = c.flags.Args(); len(args) == 0 {
			break
		}
		out, args = append(out, args[0]), args[1:]
	}
	switch {
	case len(out) < least:
		return nil, usageError{fmt.Sprintf("%s needs %s", c.name, c.command.args)}
	case len(out) > most:
		return nil, usageError{fmt.Sprintf("%s does not take %q", c.name, out[most])}
	}
	return out, nil
}

// option is an option's name as it is written.
func option(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}

// notTaken is what package flag says of a value that an option does not take.
var notTaken = regexp.MustCompile(`^invalid (?:boolean )?value (".*") for (?:flag )?-([^:]+): (.*)$`)

// mistake says what is wrong with an option, of which package flag said this.
func (c *call) mistake(said string) string {
	if name, ok := strings.CutPrefix(said, "flag provided but not defined: -"); ok {
		said = "there is no option " + option(name)
		if meant := c.meant(name); meant != "" {
			said += "; did you mean " + option(meant) + "?"
		}
		return said
	}
	if name, ok := strings.CutPrefix(said, "flag needs an argument: -"); ok {
		kind, _ := flag.UnquoteUsage(c.flags.Lookup(name))
		return fmt.Sprintf("%s needs a value: %[1]s <%s>", option(name), kind)
	}
	if text, ok := strings.CutPrefix(said, "bad flag syntax: "); ok {
		return strconv.Quote(text) + " is not an option"
	}
	m := notTaken.FindStringSubmatch(said)
	if m == nil {
		return said
	}
	if of, ok := c.flags.Lookup(m[2]).Value.(flag.Getter); ok {
		switch of.Get().(type) {
		case time.Duration:
			m[3] = "write a number with its unit, as in 30s or 5m"
		case int:
			m[3] = "write a whole number"
		case bool:
			m[3] = "write it alone"
		}
	}
	return fmt.Sprintf("%s does not take %s: %s", option(m[2]), m[1], m[3])
}

// meant is the option that a name probably stands for: the only one that it begins, or
// the one it is at most two letters away from. It is empty when there is none.
func (c *call) meant(name string) string {
	var begun []string
	near, least := "", min(3, len(name)-1)
	c.flags.VisitAll(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, name) {
			begun = append(begun, f.Name)
		}
		if n := apart(name, f.Name); n < least {
			near, least = f.Name, n
		}
	})
	if len(begun) == 1 {
		return begun[0]
	}
	return near
}

// apart counts the letters to add, leave out or replace to make one word of another.
func apart(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		before := row[0] // what was above and to the left
		row[0] = i + 1
		for j := range len(b) {
			n := before
			if a[i] != b[j] {
				n = 1 + min(before, row[j], row[j+1])
			}
			before, row[j+1] = row[j+1], n
		}
	}
	return row[len(b)]
}

// help lists the command's options.
func (c *call) help(w io.Writer) {
	fmt.Fprintf(w, "%s.\n\n  webb %s\n", c.summary, strings.TrimSpace(c.name+" [options] "+c.command.args))
	first := true
	c.flags.VisitAll(func(f *flag.Flag) {
		if first {
			fmt.Fprint(w, "\nOptions:\n")
			first = false
		}
		value, text := flag.UnquoteUsage(f)
		name := option(f.Name)
		if value != "" {
			name += " <" + value + ">"
		}
		if f.DefValue != "" && f.DefValue != "false" && f.DefValue != "0" {
			text += " (" + f.DefValue + ")"
		}
		fmt.Fprintf(w, "  %-28s %s\n", name, text)
	})
}

// release is this build's version: a release's own, or the commit it was built from.
func release() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
