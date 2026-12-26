package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/apitest"
)

// backup writes a backup of changedetection.io with these files, and returns its name.
func backup(t *testing.T, files map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	to := zip.NewWriter(&out)
	for name, text := range files {
		w, err := to.Create(name)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	return written(t, "backup.zip", out.String())
}

func written(t *testing.T, name, text string) string {
	t.Helper()
	name = filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestImportFromChangedetection(t *testing.T) {
	site := apitest.NewSite(t, "$20 a month")
	environ := []string{"WEBB_SERVER=" + apitest.Server(t, apitest.Token, "WEBB_NOTIFY_NTFY=ntfy://ntfy.example/topic"), "WEBB_TOKEN=" + apitest.Token}
	webb := func(args ...string) (string, string, int) {
		t.Helper()
		var out, errs bytes.Buffer
		status := run(t.Context(), args, &out, &errs, environ)
		return out.String(), strings.ReplaceAll(errs.String(), site.URL, "http://site"), status
	}
	files := map[string]string{
		"changedetection.json":                            `{"settings": {"application": {"notification_urls": ["ntfys://hush/topic"], "password": "hush", "scheduler_timezone_default": "Europe/Berlin"}, "requests": {"time_between_check": {"hours": 3}}}}`,
		"11111111-1111-4111-8111-111111111111/watch.json": `{"date_created": 1, "url": "` + site.URL + `/pro", "title": "Pro", "llm_intent": "a lower price", "include_filters": ["//p[1]"], "trigger_text": ["$20"], "text_should_not_be_present": ["Sold out"], "ignore_text": ["Updated"]}`,
		"22222222-2222-4222-8222-222222222222/watch.json": `{"date_created": 2, "url": "` + site.URL + `/basic", "title": "Basic", "extract_text": ["/[0-9]+/"], "conditions": [{"field": "extracted_number", "operator": "<", "value": "15"}], "include_filters": ["p"],
			"time_between_check": {"minutes": 30}, "time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, "monday": {"enabled": true, "start_time": "08:00", "duration": {"hours": "10", "minutes": "30"}}}}`,
		"33333333-3333-4333-8333-333333333333/watch.json": `{"date_created": 3, "url": "` + site.URL + `/form", "title": "Form", "method": "POST", "headers": {"Cookie": "hush"}}`,
	}
	out, errs, status := webb("import", "changedetection", backup(t, files))
	want := `2 monitors, 1 with something left out: look for "left out" in the file.
Not watched, and written as comments with the reason: form
Next: read the file, set WEBB_NOTIFY_NTFY, WEBB_MODEL_URL, WEBB_MODEL for the server, and try it with "webb monitor apply <file> --dry-run".
`
	if status != done || errs != want || strings.Contains(out, "hush") {
		t.Fatalf("%d, %s\n%s\nwant\n%s", status, out, errs, want)
	}
	name := written(t, "monitors.yaml", out)
	out, errs, status = webb("monitor", "apply", name, "--dry-run")
	want = "created    pro (dry run)\n  " + site.URL + "/pro  Plans\n  exclude_lines Updated: 0 lines\n  compared: 1 line\n  so already: page has '$20' and page lacks 'Sold out'\n" +
		"created    basic (dry run)\n  " + site.URL + "/basic  Plans\n  include_lines /[0-9]+/i: 1 line:\n    $20 a month\n  compared: 1 line\n"
	if status != done || out != want {
		t.Errorf("a dry run: %d\n%s\n%s\nwant\n%s", status, out, errs, want)
	}
	if out, errs, status := webb("monitor", "apply", name); status != done || out != "created    pro\ncreated    basic\n" {
		t.Errorf("applied: %d\n%s\n%s", status, out, errs)
	}
	if out, _, status := webb("monitor", "apply", name); status != done || out != "unchanged  pro\nunchanged  basic\n" {
		t.Errorf("applied again: %d\n%s", status, out)
	}

	// What is to be filled in keeps the file from being applied.
	files["33333333-3333-4333-8333-333333333333/watch.json"] = `{"url": "` + site.URL + `/form", "title": "Form", "headers": {"Cookie": "hush"}}`
	files["22222222-2222-4222-8222-222222222222/watch.json"] = `{"url": hush`
	out, errs, status = webb("import", "changedetection", backup(t, files))
	want = `2 monitors.
Next: read the file, set WEBB_NOTIFY_NTFY, WEBB_MODEL_URL, WEBB_MODEL for the server, fill in what is …, and try it with "webb monitor apply <file> --dry-run".
webb: could not read the watch 22222222-2222-4222-8222-222222222222: it is not valid JSON
`
	if status != failed || errs != want {
		t.Errorf("one that cannot be read: %d\n%s\nwant\n%s", status, errs, want)
	}
	name = written(t, "monitors.yaml", out)
	if _, errs, status := webb("monitor", "apply", name, "--dry-run"); status != mistaken || !strings.Contains(errs, ": form: page.headers.Cookie: … stands for a value") {
		t.Errorf("not filled in: %d, %s", status, errs)
	}
	for _, args := range [][]string{{"import"}, {"import", "changedetection"}, {"import", "other"}, {"import", "changedetection", name}, {"import", "changedetection", name + ".zip"}} {
		if out, errs, status := webb(args...); status != mistaken || out != "" || errs == "" {
			t.Errorf("%v: %d, %q, %q", args, status, out, errs)
		}
	}
}
