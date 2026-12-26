package monitors

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"io"
	"regexp"
	"strings"

	"github.com/gotry-io/webb/internal/store"
)

// hidden stands in place of what may be secret.
const hidden = "…"

// typed is what an action types, by its place in a definition.
var typed = regexp.MustCompile(`^/page/actions/\d+/with$`)

// Show is a monitor's definition as it was written, without what may be secret in it: the
// values of headers, what actions type, and what is secret in a destination.
func (r *Runner) Show(definition []byte) (jsontext.Value, error) {
	var out bytes.Buffer
	from, to := jsontext.NewDecoder(bytes.NewReader(definition)), jsontext.NewEncoder(&out)
	for {
		token, err := from.ReadToken()
		if err == io.EOF {
			return bytes.TrimSpace(out.Bytes()), nil
		}
		if err != nil {
			return nil, err
		}
		at := string(from.StackPointer())
		// Every other token within an object is a name.
		in, n := from.StackIndex(from.StackDepth())
		value := token.Kind() == '"' && (in != '{' || n%2 == 0)
		switch {
		case value && (strings.HasPrefix(at, "/page/headers/") || typed.MatchString(at)):
			token = jsontext.String(hidden)
		case value && strings.HasPrefix(at, "/notify/"):
			token = jsontext.String(r.shown(token.String()))
		}
		if err := to.WriteToken(token); err != nil {
			return nil, err
		}
	}
}

// shown is a destination as it was written, without what is secret in it.
func (r *Runner) shown(text string) string {
	if to, err := r.named.Read([]string{text}); err == nil {
		return to[0].String()
	}
	if strings.Contains(text, ":") {
		return hidden
	}
	return text // a name the server's environment holds no more
}

// Untold are the destinations of a monitor whose last attempt failed, by what they are
// shown as.
func (r *Runner) Untold(ctx context.Context, m *store.Monitor) (map[string]*store.Destination, error) {
	all, err := r.store.Destinations(ctx, m.Name)
	if err != nil {
		return nil, err
	}
	d, err := read(m.Definition)
	if err != nil {
		return nil, nil // the monitor's own failure says why
	}
	shown := map[string]string{}
	for _, text := range d.Notify {
		if to, err := r.named.Read([]string{text}); err == nil {
			shown[to[0].ID()] = to[0].String()
		}
	}
	out := map[string]*store.Destination{}
	for _, to := range all {
		if to.Error != "" {
			out[cmp.Or(shown[to.ID], "a destination the server's environment holds no more")] = to
		}
	}
	return out, nil
}
