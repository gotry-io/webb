//go:build acceptance

// Package acceptance runs the published Firecrawl SDKs against webb's server, as they
// are (docs/adr/0004). It needs Node, npm and Python 3, and the network to install the
// SDKs: make acceptance.
package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func site(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<title>Start</title><h1>Start</h1><a href="/a">To A</a>`)
		case "/a":
			fmt.Fprint(w, `<title>A</title><main><h1>Page A</h1><a href="/missing">Nothing</a></main>`)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(20 * time.Second):
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func command(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s\n%s", name, strings.Join(args, " "), err, out, &errs)
	}
	return string(out)
}

// webb starts a server and returns its address.
func webb(t *testing.T) string {
	file := filepath.Join(t.TempDir(), "webb")
	command(t, "..", "go", "build", "-o", file, "./cmd/webb")
	cmd := exec.CommandContext(t.Context(), file, "serve", "--listen", "127.0.0.1:0", "--allow-private", "--data", t.TempDir())
	cmd.Env = append(os.Environ(), "WEBB_TOKEN=token")
	log, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var text []byte
	for b := make([]byte, 4096); ; {
		n, err := log.Read(b)
		text = append(text, b[:n]...)
		if found := regexp.MustCompile(`address=(http://\S+)`).FindSubmatch(text); found != nil {
			go io.Copy(io.Discard, log)
			return string(found[1])
		}
		if err != nil {
			t.Fatalf("the server did not start: %s", text)
		}
	}
}

func TestSDKs(t *testing.T) {
	for name, sdk := range map[string]func(t *testing.T, args ...string) string{
		"python": func(t *testing.T, args ...string) string {
			dir := t.TempDir()
			command(t, "python", "python3", "-m", "venv", dir)
			python := filepath.Join(dir, "bin", "python")
			command(t, "python", python, "-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--require-hashes", "--only-binary", ":all:", "-r", "requirements.txt")
			return command(t, "python", python, append([]string{"sdk.py"}, args...)...)
		},
		"node": func(t *testing.T, args ...string) string {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS("node")); err != nil {
				t.Fatal(err)
			}
			command(t, dir, "npm", "ci", "--ignore-scripts", "--no-audit", "--no-fund")
			return command(t, dir, "node", append([]string{"sdk.js"}, args...)...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server, at := webb(t), site(t)
			var got map[string]any
			if err := json.Unmarshal([]byte(sdk(t, server, at)), &got); err != nil {
				t.Fatal(err)
			}
			for call, want := range map[string]string{
				"scrape":  `["# Page A\n\n[Nothing](@/missing)","A",200,["@/missing"]]`,
				"map":     `[["@","Start"],["@/a","To A"]]`,
				"crawl":   `["completed",2,3,["@","@/a"]]`,
				"cancel":  `[1,true,"cancelled"]`,
				"batch":   `["completed",1,2,["@/missing"]]`,
				"failure": `[422,"not_found"]`,
			} {
				var text bytes.Buffer
				e := json.NewEncoder(&text)
				e.SetEscapeHTML(false)
				if err := e.Encode(got[call]); err != nil {
					t.Fatal(err)
				}
				if s := strings.TrimSpace(strings.ReplaceAll(text.String(), at, "@")); s != want {
					t.Errorf("%s: %s, want %s", call, s, want)
				}
			}
		})
	}
}
