package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/apitest"
)

// assistant runs webb mcp with one call of a tool, and returns what it answers and what
// it writes beside.
func assistant(t *testing.T, tool, arguments string, args ...string) (answer, errs string) {
	t.Helper()
	in, client, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = stdin }()
	out, log := &record{}, &record{}
	ended := make(chan int, 1)
	go func() {
		ended <- run(t.Context(), append([]string{"mcp"}, args...), out, log, nil)
	}()
	fmt.Fprintln(client, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	fmt.Fprintf(client, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":%s}}`+"\n", tool, arguments)
	for i := 0; strings.Count(out.String(), "\n") < 2; i++ {
		if i == 2000 {
			t.Fatalf("no answers came: %s", log)
		}
		time.Sleep(5 * time.Millisecond)
	}
	client.Close()
	if status := <-ended; status != done {
		t.Errorf("status %d, %s", status, log)
	}
	in.Close()
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	for _, line := range lines {
		var m struct{ JSONRPC string }
		if err := json.Unmarshal([]byte(line), &m); err != nil || m.JSONRPC != "2.0" {
			t.Errorf("standard output holds what is no message: %s", line)
		}
	}
	return lines[len(lines)-1], log.String()
}

func TestMCP(t *testing.T) {
	page := `{"url":"` + origin(t) + `/docs/a"}`
	answer, errs := assistant(t, "scrape", page)
	if !strings.Contains(answer, "address_not_allowed") {
		t.Errorf("this machine is read without being allowed: %s", answer)
	}
	if strings.Contains(errs, "/docs/a") || strings.Count(errs, "\n") != 1 {
		t.Errorf("the log: %s", errs)
	}
	for _, option := range [][]string{{"--allow-host", "127.0.0.1"}, {"--allow-private"}} {
		if answer, _ := assistant(t, "scrape", page, option...); !strings.Contains(answer, `# /docs/a`) {
			t.Errorf("%v: %s", option, answer)
		}
	}
	if answer, _ := assistant(t, "list_monitors", "{}", "--server", apitest.Server(t, "")); !strings.Contains(answer, "0 monitors on http://127.0.0.1:") {
		t.Errorf("the monitors of a server: %s", answer)
	}
	if answer, _ := assistant(t, "list_monitors", "{}"); !strings.Contains(answer, "webb has no tool") {
		t.Errorf("monitors without a server: %s", answer)
	}
	if _, errs, status := webb(t, "mcp", "--server", "elsewhere"); status != mistaken || !strings.Contains(errs, "the address of a server") {
		t.Errorf("%q, %d", errs, status)
	}
	if _, errs, status := webb(t, "mcp", "--browser-pages", "0"); status != mistaken || errs == "" {
		t.Errorf("%q, %d", errs, status)
	}
}
