package wire

import (
	"reflect"
	"slices"
	"strings"

	"github.com/gotry-io/webb/internal/meant"
)

// probably is the option that one webb does not have probably stands for, as the end of a
// sentence: the one of that name that belongs elsewhere in the request, such as
// page.formats for formats, or one whose name is nearly the same. It is empty when that is
// not plain.
func probably(into any, path []string) string {
	last := len(path) - 1
	given, within := path[last], strings.Join(path[:last], ".")
	root := options(reflect.TypeOf(into), "", 0)
	var same, names []string
	for _, option := range root {
		if name := option[strings.LastIndexByte(option, '.')+1:]; name == given {
			same = append(same, option)
		} else {
			names = append(names, name)
		}
	}
	found := ""
	if len(same) == 1 {
		found = same[0]
	} else if near := meant.Of(given, fieldsAt(reflect.TypeOf(into), path[:last])); near != "" {
		found = strings.TrimPrefix(within+"."+near, ".")
	} else if near := meant.Of(given, names); near != "" {
		found = root[slices.IndexFunc(root, func(option string) bool { return option == near || strings.HasSuffix(option, "."+near) })]
	}
	if found == "" {
		return ""
	}
	return `; did you mean "` + found + `"?`
}

// options are those of a struct and of the structs in it, by their whole names.
func options(t reflect.Type, within string, depth int) (out []string) {
	for name, of := range fields(t) {
		out = append(out, within+name)
		if depth < 3 {
			out = append(out, options(of, within+name+".", depth+1)...)
		}
	}
	slices.Sort(out)
	return out
}

// fieldsAt are the names of the options at a place in a request.
func fieldsAt(t reflect.Type, path []string) (names []string) {
	for _, name := range path {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		switch t.Kind() {
		case reflect.Struct:
			if t = fields(t)[name]; t == nil {
				return nil
			}
		case reflect.Map, reflect.Slice:
			t = t.Elem()
		default:
			return nil
		}
	}
	for name := range fields(t) {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// fields are the options of a struct, by the names requests have for them, and none of
// anything else.
func fields(t reflect.Type) map[string]reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	out := map[string]reflect.Type{}
	for _, f := range reflect.VisibleFields(t) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			out[name] = f.Type
		}
	}
	return out
}
