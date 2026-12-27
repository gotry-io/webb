package meant

import "testing"

func TestOf(t *testing.T) {
	options := []string{"actions", "exclude", "fields", "formats", "full-page", "limit", "max-depth", "output", "wait", "wait-for", "browser-url", "model-url"}
	for given, want := range map[string]string{
		"format":     "formats",
		"o":          "output",
		"fulpage":    "full-page",
		"max_depth":  "max-depth",
		"depth":      "max-depth",
		"wait-four":  "wait-for",
		"url":        "", // two end with it
		"f":          "", // three begin with it
		"x":          "",
		"markdown":   "",
		"screenshot": "",
		"":           "",
	} {
		if got := Of(given, options); got != want {
			t.Errorf("%q: %q, want %q", given, got, want)
		}
	}
	if got := Of("scrap", nil); got != "" {
		t.Errorf("among none: %q", got)
	}
}
