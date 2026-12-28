package main

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/meant"
)

// examples are the first things people do with a command, as they can be typed. The pages
// are there to practice on (https://toscrape.com), but for those only their user has.
var examples = map[string][]string{
	"scrape": {
		`webb scrape https://quotes.toscrape.com`,
		`webb scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html --fields price=.price_color`,
		`webb scrape report.pdf --output report.md`,
	},
	"crawl": {
		`webb crawl https://quotes.toscrape.com --limit 20 --output quotes`,
		`webb crawl https://quotes.toscrape.com --limit 20 > quotes.jsonl`,
	},
	"map": {
		`webb map https://quotes.toscrape.com --search "albert einstein"`,
	},
	"session login": {
		`webb session login https://members.example.com/orders --output members.json`,
		`webb scrape https://members.example.com/orders --session members.json`,
	},
	"monitor add": {
		`webb monitor add pricing https://example.com/pricing --schedule "every 30m" --notify phone`,
		`webb monitor add lamp https://shop.example.com/lamp --fields price=.price --notify-when "price falls by 5%" --schedule "every 1h" --notify phone`,
		`webb monitor add docs https://docs.example.com/guide --site --schedule "daily at 9:00"`,
		`webb monitor add pricing https://example.com/pricing --schedule "every 30m" --dry-run`,
	},
	"monitor apply": {
		`webb monitor show pricing docs > monitors.yaml`,
		`webb monitor apply monitors.yaml --dry-run`,
	},
	"changes": {
		`webb changes pricing`,
		`webb changes --follow --json`,
	},
	"import changedetection": {
		`webb import changedetection backup.zip > monitors.yaml`,
	},
	"serve": {
		`webb serve`,
		`WEBB_NOTIFY_PHONE=ntfy://ntfy.sh/my-topic webb serve`,
	},
	"mcp": {
		`claude mcp add webb -- webb mcp`,
		`webb mcp --server http://127.0.0.1:9322`,
	},
}

// The sections in which options stand that several commands have, by what they are about.
const (
	ofSite    = "Which pages of a site"
	ofPage    = "What to take of a page"
	ofBrowser = "In the browser"
	ofRequest = "How a page is asked for"
	ofWay     = "Which browser, and which way out"
	ofModel   = "A language model of yours"
)

// sections are these in the order they are shown, below the options of the command alone.
var sections = []string{"", ofSite, ofPage, ofBrowser, ofRequest, ofWay, ofModel}

// section puts the options that are added until its end into a section.
func (c *call) section(title string) (end func()) {
	c.sort("")
	return func() { c.sort(title) }
}

// sort puts those that stand in no section yet into one.
func (c *call) sort(title string) {
	if c.shared == nil {
		c.shared = map[string]string{}
	}
	c.flags.VisitAll(func(f *flag.Flag) {
		if _, stands := c.shared[f.Name]; !stands {
			c.shared[f.Name] = title
		}
	})
}

// help says how a command is used: with examples, its own options, and those it shares.
func (c *call) help(w io.Writer) {
	fmt.Fprintf(w, "%s.\n\n  webb %s\n", c.summary, strings.TrimSpace(c.name+" [options] "+c.command.args))
	if given := examples[c.name]; given != nil {
		fmt.Fprintf(w, "\nFor example:\n  %s\n", strings.Join(given, "\n  "))
	}
	c.sort("")
	for _, title := range sections {
		first := true
		c.flags.VisitAll(func(f *flag.Flag) {
			if c.shared[f.Name] != title {
				return
			}
			if first {
				fmt.Fprintf(w, "\n%s:\n", cmp.Or(title, "Options"))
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
}

// Words that other programs have for what webb calls otherwise: what stands after "webb",
// or after a group's name, and an option.
var (
	otherCommands = map[string]string{
		"get": "scrape", "fetch": "scrape", "read": "scrape", "start": "serve", "run": "serve", "watch": "monitor add",
		"rm": "delete", "remove": "delete", "ls": "list", "create": "add", "new": "add",
	}
	otherOptions = map[string]string{
		"H": "headers", "d": "body", "data": "body", // curl
		"css": "include", "selector": "include",
		"every": "schedule", "interval": "schedule",
		"port": "listen",
	}
)

// unknown says that there is no such command, and which was probably meant, if that is
// plain. group are those that begin with the first word.
func unknown(args []string, group []command) (said string, plain bool) {
	within, given := "", args[0]
	if group != nil {
		within, given = args[0]+" ", args[1]
	}
	said = fmt.Sprintf("there is no command %q", within+given)
	var names []string
	for _, c := range commands {
		if rest, ok := strings.CutPrefix(c.name, within); ok {
			first, _, _ := strings.Cut(rest, " ")
			names = append(names, first)
		}
	}
	names = slices.Compact(names)
	is := meant.Of(given, names)
	if other := otherCommands[given]; is == "" && other != "" {
		if first, _, _ := strings.Cut(other, " "); slices.Contains(names, first) {
			is = other
		}
	}
	if is == "" && group == nil && isPage(given) {
		is = "scrape " + given
	}
	if is != "" {
		said += fmt.Sprintf("; did you mean \"webb %s\"?", within+is)
	}
	return said, is != ""
}

// isPage reports whether an argument is an address, or the name of a file.
func isPage(text string) bool {
	if strings.Contains(text, "://") || strings.Contains(text, ".") && !strings.Contains(text, " ") {
		return true
	}
	_, err := os.Stat(text)
	return err == nil
}

// meant is the option that a name probably stands for, empty when there is none.
func (c *call) meant(name string) string {
	var names []string
	c.flags.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	if other := otherOptions[name]; slices.Contains(names, other) {
		return other
	}
	return meant.Of(name, names)
}

// variables are those of the environment that webb reads. What ends in an underscore begins
// the names of several.
var variables = []string{
	"WEBB_TOKEN", "WEBB_FEED_TOKEN", "WEBB_SERVER", "WEBB_PROXY", "WEBB_BROWSER_PATH", "WEBB_BROWSER_URL",
	"WEBB_MODEL_URL", "WEBB_MODEL", "WEBB_MODEL_KEY", "WEBB_MODEL_INPUT", "WEBB_PROXY_", "WEBB_BLOCK_", "WEBB_NOTIFY_",
}

func isVariable(name string) bool {
	return slices.ContainsFunc(variables, func(v string) bool {
		return name == v || strings.HasSuffix(v, "_") && strings.HasPrefix(name, v)
	})
}

// misnamed says which variables of the environment are probably mistyped, a line for each.
// Of any other it says nothing: Kubernetes sets some for a service that is named webb.
func misnamed(environ []string) (said []string) {
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, "WEBB_") || isVariable(name) {
			continue
		}
		is := meant.Of(name, variables)
		if parts := strings.SplitN(name, "_", 3); is == "" && len(parts) == 3 {
			if is = meant.Of("WEBB_"+parts[1]+"_", variables); strings.HasSuffix(is, "_") {
				is += parts[2]
			} else {
				is = ""
			}
		} else if strings.HasSuffix(is, "_") {
			is += "<NAME>"
		}
		if is != "" {
			said = append(said, fmt.Sprintf("the environment has %s; did you mean %s?", name, is))
		}
	}
	return said
}
