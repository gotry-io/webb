// Package lint checks the boundaries between webb's packages (docs/architecture.md,
// Packages).
package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/gotry-io/webb/"

// A boundary is an import, or some of its functions, that only some packages use.
type boundary struct {
	path    string
	names   []string // none for the whole import
	allowed []string
	why     string
}

var boundaries = []boundary{
	{"time", []string{"Now", "Since", "Until", "Sleep", "After", "AfterFunc", "NewTimer", "NewTicker", "Tick"}, []string{"internal/clock"}, "tests control the time"},
	{"net", []string{"Dial", "DialTimeout"}, nil, "connections are opened where their address is checked"},
	{"net", []string{"Dialer"}, []string{"internal/address", "internal/fetch", "internal/browser"}, "connections are opened by internal/fetch, and the one to a browser by internal/browser"},
	{"crypto/tls", []string{"Dial", "DialWithDialer", "Dialer"}, []string{"internal/fetch"}, "connections are opened by internal/fetch"},
	{"net/http", []string{"Client", "DefaultClient", "Get", "Head", "Post", "PostForm", "Transport", "DefaultTransport"}, []string{"internal/fetch"}, "requests are made by internal/fetch"},
	{"net/smtp", nil, []string{"internal/notify"}, "only notifications are mail"},
	{"net/smtp", []string{"Dial", "SendMail"}, nil, "connections are opened by internal/fetch"},
	{"os", []string{"Getenv", "LookupEnv", "Environ"}, []string{"cmd/webb"}, "the environment is read in one place"},
	{"database/sql", nil, []string{"internal/store"}, "only the store touches the database"},
	{module + "internal/api", nil, []string{"cmd/webb", "internal/apitest"}, "the command puts the parts together"},
	{module + "internal/mcp", nil, []string{"cmd/webb"}, "the command puts the parts together"},
	{module + "internal/browser", nil, []string{"cmd/webb"}, "the command puts the parts together"},
}

// httpUsers are the packages that import net/http, and why.
var httpUsers = map[string]string{
	"internal/fetch":   "makes the requests",
	"internal/scrape":  "names the headers of a request",
	"internal/session": "names the headers of an answer",
	"internal/notify":  "names the headers and statuses of a request",
	"internal/client":  "names the headers and statuses of a request",
	"internal/model":   "names the headers and statuses of a request",
	"internal/api":     "answers requests",
	"internal/mcp":     "answers the requests of assistants",
	"internal/apitest": "answers requests in tests",
	"cmd/webb":         "runs the server",
}

func TestBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.IndexAny(d.Name(), "._") == 0 && path != root { // as Go does
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		checked++
		dir, _ := filepath.Rel(root, filepath.Dir(path))
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		imports := map[string]string{} // by the name the file uses
		for _, spec := range file.Imports {
			name, _ := strconv.Unquote(spec.Path.Value)
			local := name[strings.LastIndexByte(name, '/')+1:]
			if spec.Name != nil {
				local = spec.Name.Name
			}
			imports[local] = name
			if name == "net/http" && httpUsers[filepath.ToSlash(dir)] == "" {
				t.Errorf("%s imports net/http: requests are made by internal/fetch and answered by internal/api", path)
			}
			for _, b := range boundaries {
				if b.path == name && b.names == nil && !slices.Contains(b.allowed, filepath.ToSlash(dir)) {
					t.Errorf("%s imports %s: %s", path, name, b.why)
				}
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := sel.X.(*ast.Ident)
			if !ok || x.Obj != nil {
				return true
			}
			for _, b := range boundaries {
				if imports[x.Name] == b.path && slices.Contains(b.names, sel.Sel.Name) && !slices.Contains(b.allowed, filepath.ToSlash(dir)) {
					t.Errorf("%s: %s.%s: %s", set.Position(sel.Pos()), x.Name, sel.Sel.Name, b.why)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 15 {
		t.Fatalf("only %d files were checked", checked)
	}
}

// local are paths on somebody's machine, which tools write into the files they generate.
var local = regexp.MustCompile(`(^|[^\w.])(/Users|/home|/Volumes|/private/(tmp|var)|/var/folders|[A-Z]:\\Users)[/\\][\w.-]`)

func TestNoPathsOfAMachine(t *testing.T) {
	for text, want := range map[string]bool{
		"# via -r /private/tmp/a/req.in": true, `C:\Users\a`: true, "/home/a": true,
		"https://example.com/home/a": false, "/private/": false, "/homepage/a": false,
	} {
		if local.MatchString(text) != want {
			t.Errorf("%s: want %t", text, want)
		}
	}
	root := filepath.Join("..", "..")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, _ := filepath.Rel(root, path)
		// What Git does not keep, by .gitignore, and this file's examples.
		if d.IsDir() && slices.Contains([]string{".git", "private", "dist", "data", "node_modules"}, d.Name()) {
			return filepath.SkipDir
		}
		// In a worktree, .git is a file that names the repository's place.
		if d.IsDir() || name == ".git" || name == "webb" || filepath.ToSlash(name) == "internal/lint/lint_test.go" {
			return nil
		}
		checked++
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(text), "\n") {
			if local.MatchString(line) {
				t.Errorf("%s:%d names a path of somebody's machine: %s", name, i+1, line)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d files were checked", checked)
	}
}
