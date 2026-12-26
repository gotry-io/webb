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
	"runtime/debug"
	"strings"
	"syscall"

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
	name    string
	args    string
	summary string
	run     func(ctx context.Context, c *call) error
}

var commands = []command{
	{"scrape", "<url>...", "Read pages", scrapePages},
	{"crawl", "<url>", "Read a site", crawlSite},
	{"map", "<url>", "List a site's addresses", mapSite},
	{"serve", "", "Run the server", serve},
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

// errReported is a failure that was already told.
var errReported = errors.New("reported")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Environ()))
}

func run(ctx context.Context, args []string, out, errs io.Writer, environ []string) int {
	if len(args) == 0 {
		usage(errs)
		return mistaken
	}
	name := args[0]
	if name == "help" || name == "--help" || name == "-h" {
		if len(args) == 1 {
			usage(out)
			return done
		}
		name, args = args[1], []string{args[1], "--help"}
	}
	for _, cmd := range commands {
		if cmd.name != name {
			continue
		}
		c := &call{command: cmd, args: args[1:], out: out, err: errs, environ: environ, flags: flag.NewFlagSet(name, flag.ContinueOnError)}
		c.flags.SetOutput(io.Discard)
		err := cmd.run(ctx, c)
		switch wrong, _ := errors.AsType[usageError](err); {
		case err == nil:
			return done
		case errors.Is(err, flag.ErrHelp):
			c.help(out)
			return done
		case errors.Is(err, errReported):
			return failed
		case wrong.message != "":
			fmt.Fprintf(errs, "webb: %s\nRun \"webb help %s\" for its options.\n", wrong.message, name)
			return mistaken
		case failure.Is(err, failure.InvalidRequest):
			fmt.Fprintf(errs, "webb: %s\n", failure.Of(err).Message)
			return mistaken
		default:
			fmt.Fprintf(errs, "webb: %v\n", err)
			return failed
		}
	}
	fmt.Fprintf(errs, "webb: there is no command %q\n", name)
	usage(errs)
	return mistaken
}

func usage(w io.Writer) {
	fmt.Fprint(w, "webb reads web pages.\n\n")
	for _, c := range commands {
		fmt.Fprintf(w, "  webb %-20s %s\n", strings.TrimSpace(c.name+" "+c.args), c.summary)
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
			return nil, usageError{strings.Replace(err.Error(), " -", " --", 1)}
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
		name := "--" + f.Name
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
