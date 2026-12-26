package browser

import (
	"os/exec"
	"runtime"
)

// names are what Chrome and Chromium are called, the first found being used.
var names = map[string][]string{
	"darwin": {
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"chromium", "google-chrome",
	},
	// Debian's /usr/bin/chromium-headless-shell is a script that passes no signal on.
	"linux": {"headless-shell", "/usr/lib/chromium/chromium-headless-shell", "chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "/snap/bin/chromium"},
}

// Find is the path of the Chrome or Chromium on this machine, or empty.
func Find() string {
	for _, name := range names[runtime.GOOS] {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}
