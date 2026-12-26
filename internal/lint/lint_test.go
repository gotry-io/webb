// Package lint checks the boundaries between webb's packages (docs/architecture.md,
// Packages).
package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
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
	{"os", []string{"Getenv", "LookupEnv", "Environ"}, []string{"cmd/webb"}, "the environment is read in one place"},
	{"database/sql", nil, []string{"internal/store"}, "only the store touches the database"},
	{module + "internal/api", nil, []string{"cmd/webb"}, "the command puts the parts together"},
	{module + "internal/browser", nil, []string{"cmd/webb"}, "the command puts the parts together"},
}

// httpUsers are the packages that import net/http, and why.
var httpUsers = map[string]string{
	"internal/fetch":  "makes the requests",
	"internal/scrape": "names the headers of a request",
	"internal/api":    "answers requests",
	"cmd/webb":        "runs the server",
}

func TestBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != root {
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
