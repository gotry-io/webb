// Package packaging holds what webb is released with (docs/design/release.md). This
// checks install.sh against releases served from this machine.
package packaging

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// archive is a release's archive, whose webb is a script that says its version.
func archive(t *testing.T, version string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for name, text := range map[string]string{"webb": "#!/bin/sh\necho webb " + version + "\n", "LICENSE": "a license"} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestInstall(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl on this machine")
	}
	name := "webb-" + runtime.GOOS + "-" + runtime.GOARCH + ".tar.gz"
	newest, older := archive(t, "1.1.0"), archive(t, "1.0.0")
	files := map[string][]byte{
		"/latest/download/" + name:         newest,
		"/latest/download/SHA256SUMS":      fmt.Appendf(nil, "%x  webb-plan9-mips.tar.gz\n%x  %s\n", sha256.Sum256(older), sha256.Sum256(newest), name),
		"/download/v1.0.0/" + name:         older,
		"/download/v1.0.0/SHA256SUMS":      fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(older), name),
		"/download/v0.9.0-bad/" + name:     newest,
		"/download/v0.9.0-bad/SHA256SUMS":  fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(older), name),
		"/download/v0.9.0-less/" + name:    newest,
		"/download/v0.9.0-less/SHA256SUMS": fmt.Appendf(nil, "%x  webb-plan9-mips.tar.gz\n", sha256.Sum256(newest)),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files[r.URL.Path] == nil {
			http.NotFound(w, r)
			return
		}
		w.Write(files[r.URL.Path])
	}))
	defer server.Close()

	// The script's own curl, which finds GitHub's releases on this machine.
	tools := t.TempDir()
	err = os.WriteFile(filepath.Join(tools, "curl"), []byte(`#!/bin/sh
for word; do
	shift
	case $word in
		https://github.com/gotry-io/webb/releases/*) word=`+server.URL+`/${word#https://github.com/gotry-io/webb/releases/} ;;
		=https) word==http ;;
	esac
	set -- "$@" "$word"
done
exec '`+curl+`' "$@"
`), 0o755)
	if err != nil {
		t.Fatal(err)
	}

	home := t.TempDir()
	install := func(settings ...string) (string, error) {
		c := exec.CommandContext(t.Context(), "sh", "install.sh")
		c.Env = append([]string{"HOME=" + home, "PATH=" + tools + ":" + os.Getenv("PATH"), "TMPDIR=" + t.TempDir()}, settings...)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	in := filepath.Join(home, ".local", "bin")
	installed := func(dir string) string {
		out, _ := exec.CommandContext(t.Context(), filepath.Join(dir, "webb"), "version").Output()
		return strings.TrimSpace(string(out))
	}

	for _, c := range []struct {
		name     string
		settings []string
		fails    bool
		says     string
		dir      string
		want     string
	}{
		{"a version whose archive was changed", []string{"WEBB_VERSION=0.9.0-bad"}, true, name + " does not match its checksum", in, ""},
		{"a version without this archive's checksum", []string{"WEBB_VERSION=0.9.0-less"}, true, "no checksum for " + name, in, ""},
		{"a version there is not", []string{"WEBB_VERSION=3.0.0"}, true, "/download/v3.0.0/" + name + " could not be downloaded", in, ""},
		{"a version", []string{"WEBB_VERSION=1.0.0"}, false, "Add " + in + " to your PATH", in, "webb 1.0.0"},
		{"the latest over it", nil, false, "webb 1.1.0 is installed in " + in, in, "webb 1.1.0"},
		{"the old one again, as its tag is written", []string{"WEBB_VERSION=v1.0.0"}, false, "webb 1.0.0 is installed", in, "webb 1.0.0"},
		{"a failure leaves what is there", []string{"WEBB_VERSION=0.9.0-bad"}, true, "webb was not installed", in, "webb 1.0.0"},
		{"another directory", []string{"WEBB_INSTALL_DIR=" + filepath.Join(home, "a b")}, false, "webb 1.1.0", filepath.Join(home, "a b"), "webb 1.1.0"},
	} {
		out, err := install(c.settings...)
		if (err != nil) != c.fails {
			t.Errorf("%s: %v: %s", c.name, err, out)
		}
		if !strings.Contains(out, c.says) {
			t.Errorf("%s: want %q in: %s", c.name, c.says, out)
		}
		if got := installed(c.dir); got != c.want {
			t.Errorf("%s: %q is installed, want %q", c.name, got, c.want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(in, ".webb*")); left != nil {
		t.Errorf("left behind: %v", left)
	}
}
