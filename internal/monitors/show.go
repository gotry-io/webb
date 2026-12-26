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

// secret says whether a place in a definition may hold a secret: the values of headers,
// and what actions type.
func secret(at string) bool { return strings.HasPrefix(at, "/page/headers/") || typed.MatchString(at) }

// Show is a monitor's definition as it was written, without what may be secret in it, and
// what is secret in a destination.
func (r *Runner) Show(definition []byte) (jsontext.Value, error) {
	return each(definition, func(at, value string) (string, error) {
		switch {
		case secret(at):
			return hidden, nil
		case strings.HasPrefix(at, "/notify/"):
			return r.shown(value), nil
		}
		return value, nil
	})
}

// unhidden refuses a definition as it was shown, whose secrets would be lost.
func unhidden(definition []byte) error {
	_, err := each(definition, func(at, value string) (string, error) {
		where := strings.ReplaceAll(at[1:], "/", ".")
		switch {
		case secret(at) && value == hidden:
			return "", invalid("%s: %s stands for a value that webb does not show; write the value itself", where, hidden)
		case (at == "/url" || strings.HasPrefix(at, "/urls/")) && strings.Contains(value, hidden):
			return "", invalid("%s: %s stands for something left out; write the whole address, and %%E2%%80%%A6 where the character belongs to it", where, hidden)
		}
		return value, nil
	})
	return err
}

// each gives a definition with its texts as do makes them, given where each stands, which
// is a JSON pointer.
func each(definition []byte, do func(at, value string) (string, error)) (jsontext.Value, error) {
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
		if token.Kind() == '"' && (in != '{' || n%2 == 0) {
			value, err := do(at, token.String())
			if err != nil {
				return nil, err
			}
			token = jsontext.String(value)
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
	return text // a name, which is no secret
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
	for _, to := range r.named.Missing(d.Notify) {
		shown[to.ID()] = to.String()
	}
	out := map[string]*store.Destination{}
	for _, to := range all {
		if to.Error != "" {
			out[cmp.Or(shown[to.ID], hidden)] = to
		}
	}
	return out, nil
}
