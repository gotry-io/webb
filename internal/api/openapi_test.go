package api

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/condition"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

func TestTheRoutesAreDescribed(t *testing.T) {
	d := described(t)
	has := []string{"GET /health"}
	for _, r := range (&Server{}).routes() {
		has = append(has, r.pattern)
		op := d.operations[r.pattern]
		if op == nil {
			continue // said below
		}
		var named []string
		for _, p := range op.Parameters {
			if p.In == "query" {
				named = append(named, p.Name)
			}
		}
		same(t, "the parameters of "+r.pattern, named, r.query)
	}
	same(t, "the operations", slices.Collect(maps.Keys(d.operations)), has)
	if address := strings.TrimPrefix(d.Servers[0].URL, "http://"); !strings.Contains(read(t, "../../cmd/webb/serve.go"), `"listen", "`+address+`"`) {
		t.Errorf("webb serve does not listen at %s", address)
	}
}

// A form is a Go type that a schema describes. What is asked with it has defaults, and
// what is answered members that are always there.
type form struct {
	value any
	asked bool
}

// forms are those of the parts that others are made of; what they hold is compared with
// them.
var forms = map[string]form{
	"PageOptions":     {scrape.Defaults(), true},
	"SiteOptions":     {site.Defaults().Choice, true},
	"ScrapeRequest":   {scrapeRequest(), true},
	"MapRequest":      {mapRequest(), true},
	"ReadingOptions":  {site.NewRequest().Pages, true},
	"CrawlRequest":    {crawlRequest{Request: site.NewRequest()}, true},
	"MonitorRequest":  {monitors.Defaults(), true},
	"SessionRequest":  {session.State{}, true},
	"Page":            {scrape.Document{}, false},
	"Listing":         {site.Listing{}, false},
	"Crawl":           {crawls.Standing{}, false},
	"UnreadPage":      {scrape.Unread{}, false},
	"Monitor":         {watching{}, false},
	"MonitorTrial":    {trial{}, false},
	"TrialReading":    {monitors.Reading{}, false},
	"MonitorPage":     {watched{}, false},
	"Check":           {checked{}, false},
	"Change":          {change{}, false},
	"Session":         {holding{}, false},
	"SessionList":     {sessionList{}, false},
	"Destination":     {target{}, false},
	"DestinationList": {targetList{}, false},
	"Failure":         {failure.Error{}, false},
	"Warning":         {failure.Warning{}, false},
	"CrawlList":       {crawlList{}, false},
	"CrawlPages":      {crawlPages{}, false},
	"MonitorList":     {monitorList{}, false},
	"MonitorPages":    {monitorPages{}, false},
	"CheckList":       {checkList{}, false},
	"ChangeList":      {changeList{}, false},
}

type scrapeOf struct {
	URL string `json:"url"`
	scrape.Options
}

type mapOf struct {
	URL string `json:"url"`
	site.MapOptions
}

func scrapeRequest() scrapeOf { return scrapeOf{Options: scrape.Defaults()} }
func mapRequest() mapOf       { return mapOf{MapOptions: site.MapDefaults()} }

// kept are the types of what the store holds as JSON.
var kept = map[string]reflect.Type{
	"watching.Definition": reflect.TypeFor[monitors.Definition](),
	"trial.Definition":    reflect.TypeFor[monitors.Definition](),
	"watched.SetAside":    reflect.TypeFor[[]compare.Aside](),
	"change.Conditions":   reflect.TypeFor[[]condition.Finding](),
	"change.Model":        reflect.TypeFor[model.Verdict](),
	"change.Difference":   reflect.TypeFor[compare.Difference](),
	"change.Screenshot":   reflect.TypeFor[compare.Shown](),
	"change.Before":       reflect.TypeFor[compare.Content](),
	"change.After":        reflect.TypeFor[compare.Content](),
}

func TestTheTypesAreDescribed(t *testing.T) {
	d := described(t)
	for name, f := range forms {
		s := d.whole(&schema{Ref: "#/components/schemas/" + name})
		typ := reflect.TypeOf(f.value)
		agree(t, name, s, typ, f.asked)
		if f.asked {
			text, err := wire.Write(f.value)
			if err != nil {
				t.Fatal(err)
			}
			begins(t, name, s, text)
		}
	}
}

// A member is one of a Go type's JSON.
type member struct {
	typ    reflect.Type
	always bool // it is in every answer
	asked  bool // it is as its user wrote it
}

func members(typ reflect.Type, asked bool) map[string]member {
	out := map[string]member{}
	for f := range typ.Fields() {
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		of, known := kept[typ.Name()+"."+f.Name]
		if !known {
			of = f.Type
		}
		switch {
		case name == "-" || !f.IsExported() && !f.Anonymous:
		case f.Anonymous && name == "":
			maps.Copy(out, members(of, asked))
		case options == "embed":
			maps.Copy(out, members(of, true))
		default:
			out[name] = member{of, !strings.Contains(options, "omit") && !asked, asked}
		}
	}
	return out
}

// duration is how the description says that a text is one.
const duration = `^([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+$`

// agree compares a schema with the type that is read or written with it.
func agree(t *testing.T, at string, s *schema, typ reflect.Type, asked bool) {
	t.Helper()
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	is := func(kind string) bool {
		t.Helper()
		if s.Type != kind {
			t.Errorf("%s is described as %q, and is %s", at, s.Type, kind)
		}
		return s.Type == kind
	}
	if forms, ok := reflect.New(typ).Interface().(json.UnmarshalerFrom); ok && asked {
		// A text alone stands for more.
		if len(s.OneOf) != 2 || s.OneOf[0].Type != "string" {
			t.Errorf("%s: a %T has two forms, a text first", at, forms)
			return
		}
		if s = s.OneOf[1]; typ.Kind() == reflect.Slice {
			typ = reflect.SliceOf(typ.Elem())
		}
	}
	switch {
	case typ == reflect.TypeFor[time.Duration]():
		if is("string") && s.Pattern != duration {
			t.Errorf("%s is a duration", at)
		}
	case typ == reflect.TypeFor[time.Time]():
		if is("string") && s.Format != "date-time" {
			t.Errorf("%s is a time", at)
		}
	case typ == reflect.TypeFor[scrape.PNG]():
		is("string")
	case typ == reflect.TypeFor[jsontext.Value]():
		is("") // any
	case typ.Kind() == reflect.Interface:
		// It is one of several, which the answers show.
		if len(s.OneOf) < 2 {
			t.Errorf("%s does not say what it may be", at)
		}
	case typ.Kind() == reflect.Bool:
		is("boolean")
	case typ.Kind() == reflect.Int:
		is("integer")
	case typ.Kind() == reflect.Float64:
		is("number")
	case typ.Kind() == reflect.String:
		is("string")
	case typ.Kind() == reflect.Slice:
		if is("array") {
			agree(t, at+"[]", s.Items, typ.Elem(), asked)
		}
	case typ.Kind() == reflect.Map && s.Properties != nil:
		for name, p := range s.Properties {
			agree(t, at+"."+name, p, typ.Elem(), asked)
		}
	case typ.Kind() == reflect.Map:
		if is("object") && s.Additional != nil {
			agree(t, at+"{}", s.Additional, typ.Elem(), asked)
		} else {
			t.Errorf("%s does not say what it holds", at)
		}
	case typ.Kind() == reflect.Struct:
		if !is("object") {
			return
		}
		has := members(typ, asked)
		for name, m := range has {
			p := s.Properties[name]
			if p == nil {
				t.Errorf("%s.%s is not described", at, name)
				continue
			}
			agree(t, at+"."+name, p, m.typ, m.asked)
			if always := slices.Contains(s.Required, name); always != m.always && !m.asked {
				t.Errorf("%s.%s is described as required: %t, and is always there: %t", at, name, always, m.always)
			}
		}
		for name := range s.Properties {
			if _, known := has[name]; !known {
				t.Errorf("%s.%s is described and does not exist", at, name)
			}
		}
	default:
		t.Errorf("%s: a %s cannot be compared", at, typ)
	}
}

// begins compares the defaults a schema names with the values that a request is read
// over. One that is empty may go without.
func begins(t *testing.T, at string, s *schema, value jsontext.Value) {
	t.Helper()
	if s.Type == "object" && s.Properties != nil && value.Kind() == '{' {
		var held map[string]jsontext.Value
		if err := json.Unmarshal(value, &held); err != nil {
			t.Fatal(err)
		}
		for name, p := range s.Properties {
			if v, ok := held[name]; ok {
				begins(t, at+"."+name, p, v)
			} else if p.Default != nil {
				t.Errorf("%s.%s is described with a default and has none", at, name)
			}
		}
		return
	}
	empty := slices.Contains([]string{`""`, `[]`, `{}`, `null`}, string(value))
	if s.Default == nil && !empty || s.Default != nil && !equal(s.Default, value) {
		t.Errorf("%s has the default %s, and is described with %s", at, value, s.Default)
	}
}

func equal(a, b jsontext.Value) bool {
	a, b = a.Clone(), b.Clone()
	return a.Canonicalize() == nil && b.Canonicalize() == nil && string(a) == string(b)
}

// sets are the constants that a set of values is made of, by one name of each group.
var sets = map[string][][2]string{
	"PageOptions.formats[]": {{"../scrape", "Markdown"}},
	"PageOptions.content":   {{"../scrape", "Main"}},
	"PageOptions.addresses": {{"../scrape", "AllAddresses"}},
	"PageOptions.browser":   {{"../scrape", "Auto"}},
	"PageOptions.identity":  {{"../scrape", "AsWebb"}},
	"PageOptions.method":    {{"../scrape", "Get"}},
	"SiteOptions.scope":     {{"../site", "ScopePath"}},
	"SiteOptions.sitemap":   {{"../site", "Include"}},
	"Crawl.state":           {{"../store", "Running"}},
	"Monitor.state":         {{".", "active"}},
	"Outcome":               {{"../monitors", "Created"}},
	"PageState":             {{"../store", "Same"}},
	"Change.kind":           {{"../store", "PageNew"}},
	"Line.op":               {{"../compare", "Kept"}},
	"Entry.op":              {{"../compare", "Came"}},
	"SetAside.reason":       {{"../compare", "Clock"}},
	"FoundLines.option":     {{"../content", "IncludeLines"}},
	"Destination.kind":      {{"../notify", "webhook"}},
	"FailureCode":           {{"../failure", "InvalidRequest"}, {".", "unauthorized"}, {"../notify", "NotDelivered"}},
	"WarningCode":           {{"../failure", "WarnAction"}},
}

func TestTheSetsOfValuesAreDescribed(t *testing.T) {
	d := described(t)
	found := map[string]bool{}
	var look func(at string, s *schema)
	look = func(at string, s *schema) {
		if s == nil {
			return
		}
		if s.Enum != nil {
			groups, known := sets[at]
			if !known {
				t.Errorf("%s: say in sets which constants these are", at)
			}
			found[at] = true
			var has []string
			for _, g := range groups {
				has = append(has, constants(t, g[0], g[1])...)
			}
			same(t, at, s.Enum, has)
		}
		for name, p := range s.Properties {
			look(at+"."+name, p)
		}
		look(at+"[]", s.Items)
		look(at+"{}", s.Additional)
		for _, p := range append(slices.Clone(s.AllOf), s.OneOf...) {
			look(at, p)
		}
	}
	for name, s := range d.Parts.Schemas {
		look(name, s)
	}
	same(t, "the sets of values", slices.Collect(maps.Keys(found)), slices.Collect(maps.Keys(sets)))
	same(t, "the states a check counts", slices.Collect(maps.Keys(d.Parts.Schemas["Check"].Properties["page_counts"].Properties)), d.Parts.Schemas["PageState"].Enum)
}

// constants are the texts of the group of constants in a package that has a name.
func constants(t *testing.T, dir, name string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.CONST {
				continue
			}
			var texts []string
			has := false
			for _, spec := range group.Specs {
				spec := spec.(*ast.ValueSpec)
				for i, n := range spec.Names {
					has = has || n.Name == name
					if i < len(spec.Values) {
						if v, ok := spec.Values[i].(*ast.BasicLit); ok && v.Kind == token.STRING {
							text, _ := strconv.Unquote(v.Value)
							texts = append(texts, text)
						}
					}
				}
			}
			if has {
				return texts
			}
		}
	}
	t.Fatalf("%s has no constant %s", dir, name)
	return nil
}

// with are the options that others need beside them.
var with = map[string]object{
	"wait":                {"timeout": "5m"},
	"actions":             {"timeout": "5m"},
	"actions[].times":     {"click": "a"},
	"actions[].then_each": {"click_each": "a"},
	"actions[].keep":      {"click_each": "a"},
	"actions[].fill":      {"with": "a"},
	"actions[].with":      {"fill": "a"},
	"actions[].select":    {"option": "a"},
	"actions[].option":    {"select": "a"},
	"actions[].in":        {"scroll": 1},
	"actions[].optional":  {"click": "a"},
	"fields{}.required":   {"selector": "a"},
	"fields{}.match":      {"selector": "a"},
	"fields{}.above":      {"selector": "a"},
	"fields{}.all":        {"selector": "a"},
	"entries.selector":    {"fields": object{"a": "a"}},
	"entries.path":        {"fields": object{"a": object{"path": "a"}}},
	"entries.key":         {"selector": "a", "fields": object{"a": "a"}},
	"entries.fields":      {"selector": "a"},
	"entries.section":     {"selector": "a", "fields": object{"a": "a"}},
	"entries.allow_empty": {"selector": "a", "fields": object{"a": "a"}},
}

func TestTheLimitsAreDescribed(t *testing.T) {
	d, s := described(t), server(t, "")
	asked := func(text []byte, q any, compile func() error, at *string) error {
		if err := wire.Read(text, q); err != nil {
			return err
		}
		if err := compile(); err != nil || at == nil {
			return err
		}
		_, err := parse(*at)
		return err
	}
	for name, test := range map[string]struct {
		least object
		take  func(text []byte) error
	}{
		"ScrapeRequest": {object{"url": "a.example"}, func(text []byte) error {
			q := scrapeRequest()
			return asked(text, &q, q.Compile, &q.URL)
		}},
		"MapRequest": {object{"url": "a.example"}, func(text []byte) error {
			q := mapRequest()
			return asked(text, &q, q.Compile, &q.URL)
		}},
		"CrawlRequest": {object{"url": "a.example"}, func(text []byte) error {
			q := site.NewRequest()
			return asked(text, &q, q.Compile, nil)
		}},
		"MonitorRequest": {object{"urls": []string{s.URL}, "schedule": "every 720h"}, func(text []byte) error {
			if status, body := ask(t, "PUT", s.URL+"/v1/monitors/a", string(text)); status != http.StatusOK && status != http.StatusCreated {
				return errors.New(why(body)["message"].(string))
			}
			return nil
		}},
		"SessionRequest": {object{"hosts": []string{"a.example"}, "cookies": []object{{"name": "a", "domain": ".example"}, {"name": "a", "domain": "a"}, {"name": "a", "domain": "app.example.com"}}}, func(text []byte) error {
			_, err := session.Read(text, time.Now())
			return err
		}},
	} {
		whole := d.whole(&schema{Ref: "#/components/schemas/" + name})
		sent := func(to func(text []byte) error) func(request object) error {
			return func(request object) error {
				text, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				return to(text)
			}
		}
		try, fits := sent(test.take), sent(compiled(whole))
		if err := try(test.least); err != nil {
			t.Errorf("%s: %v is refused: %v", name, test.least, err)
		}
		for _, option := range whole.Required {
			request := maps.Clone(test.least)
			if delete(request, option); try(request) == nil {
				t.Errorf("%s: %s is not required", name, option)
			}
		}
		for option, p := range whole.Properties {
			if option == "page" || option == "notify" || name == "MonitorRequest" && d.whole(&schema{Ref: "#/components/schemas/CrawlRequest"}).Properties[option] != nil {
				continue // checked by itself
			}
			request := func(v any) object {
				out := maps.Clone(test.least)
				switch option { // one takes the place of the other
				case "site":
					delete(out, "urls")
				case "urls":
					delete(out, "url")
				}
				maps.Copy(out, with[option])
				out[option] = v
				return out
			}
			taken, refused := edges(t, name+"."+option, p)
			for _, v := range taken {
				if err := cmp.Or(fits(request(v)), try(request(v))); err != nil {
					t.Errorf("%s: %s may be %.50v by its description, and is refused: %v", name, option, fmt.Sprint(v), err)
				}
			}
			for _, v := range refused {
				if err := try(request(v)); err == nil || !strings.Contains(err.Error(), option) {
					t.Errorf("%s: %s may not be %.50v by its description, and the answer to it is: %v", name, option, fmt.Sprint(v), err)
				}
			}
		}
	}
	for _, name := range []string{"MonitorRequest", "CrawlRequest"} {
		if most := d.whole(&schema{Ref: "#/components/schemas/" + name}).Properties["notify"].MaxItems; most == nil || *most != notify.MaxDestinations {
			t.Errorf("a %s has at most %d destinations", name, notify.MaxDestinations)
		}
	}
}

// told are the bounds that a description gives in words.
var told = regexp.MustCompile("`\"(\\w+)\"` to `\"(\\w+)\"`|up to `\"(\\w+)\"`|up to ([\\d,]+)|at most ([\\d,]+)")

// edges are the values at the ends of what a schema allows and those just beyond them, and
// what it gives for a default and for examples.
func edges(t *testing.T, at string, s *schema) (taken, refused []any) {
	t.Helper()
	words := told.FindStringSubmatch(s.Description)
	number := func(i int) *int {
		if words == nil || words[i] == "" {
			return nil
		}
		n, err := strconv.Atoi(strings.ReplaceAll(words[i], ",", ""))
		if err != nil {
			t.Fatal(err)
		}
		return &n
	}
	// times puts so many of a value in a list or an object.
	times := func(n int, put func(i int) any) []any {
		out := []any{}
		for i := range n {
			out = append(out, put(i))
		}
		return out
	}
	switch {
	case s.OneOf != nil:
		for _, one := range s.OneOf {
			a, b := edges(t, at, one)
			taken, refused = append(taken, a...), append(refused, b...)
		}
	case s.Enum != nil:
		for _, v := range s.Enum {
			taken = append(taken, v)
		}
		refused = append(refused, "none of them")
	case s.Pattern == duration:
		if words == nil {
			t.Errorf("%s: say how long it may be", at)
			return
		}
		least, most := time.Duration(0), words[3]
		if words[1] != "" {
			least, _ = time.ParseDuration(words[1])
			most = words[2]
		}
		up, err := time.ParseDuration(most)
		if err != nil {
			t.Fatal(err)
		}
		taken = append(taken, wire.Duration(least), wire.Duration(up))
		refused = append(refused, wire.Duration(least-time.Millisecond), wire.Duration(up+time.Millisecond))
	case s.Type == "integer":
		if s.Minimum == nil {
			t.Errorf("%s: say from where it goes", at)
			return
		}
		taken, refused = append(taken, *s.Minimum), append(refused, *s.Minimum-1)
		if most := number(4); most != nil && (s.Maximum == nil || *most != *s.Maximum) {
			t.Errorf("%s: its words and its maximum disagree", at)
		}
		if s.Maximum != nil {
			taken, refused = append(taken, *s.Maximum), append(refused, *s.Maximum+1)
		} else {
			taken = append(taken, 1<<30)
		}
	case s.Type == "string" && s.MaxLength != nil:
		taken = append(taken, strings.Repeat("a", *s.MaxLength))
		refused = append(refused, strings.Repeat("a", *s.MaxLength+1))
	case s.Type == "array":
		a, b := edges(t, at+"[]", s.Items)
		for _, v := range a {
			taken = append(taken, []any{v})
		}
		for _, v := range b {
			refused = append(refused, []any{v})
		}
		one := func(i int) any {
			if s.UniqueItems {
				return "a" + strconv.Itoa(i)
			}
			return least(s.Items)
		}
		if s.UniqueItems {
			refused = append(refused, []any{one(0), one(0)})
		}
		if s.MinItems != nil {
			taken = append(taken, times(*s.MinItems, one))
			refused = append(refused, times(*s.MinItems-1, one))
		}
		most := s.MaxItems
		if most == nil {
			most = number(5)
		}
		if most != nil {
			taken = append(taken, times(*most, one))
			refused = append(refused, times(*most+1, one))
		}
	case s.Type == "object" && s.Additional != nil:
		a, b := edges(t, at+"{}", s.Additional)
		for _, v := range a {
			taken = append(taken, object{"a": v})
		}
		for _, v := range b {
			refused = append(refused, object{"a": v})
		}
		many := func(n int) object {
			out := object{}
			for i := range n {
				out["f"+strconv.Itoa(i)] = least(s.Additional)
			}
			return out
		}
		if s.MinProperties != nil {
			refused = append(refused, many(*s.MinProperties-1))
		}
		if s.MaxProperties != nil {
			taken, refused = append(taken, many(*s.MaxProperties)), append(refused, many(*s.MaxProperties+1))
		}
	case s.Type == "object":
		for name, p := range s.Properties {
			beside := func(v any) object {
				out := needed(s)
				maps.Copy(out, with[at[strings.IndexByte(at, '.')+1:]+"."+name])
				out[name] = v
				return out
			}
			a, b := edges(t, at+"."+name, p)
			for _, v := range a {
				taken = append(taken, beside(v))
			}
			for _, v := range b {
				refused = append(refused, beside(v))
			}
		}
	}
	if s.Default != nil {
		taken = append(taken, s.Default)
	}
	for _, e := range s.Examples {
		taken = append(taken, e)
	}
	return taken, refused
}

// least is a value that a schema allows and that says little.
func least(s *schema) any {
	switch {
	case s.Examples != nil && s.Type == "string":
		return s.Examples[0]
	case s.OneOf != nil:
		return least(s.OneOf[0])
	case s.Enum != nil:
		return s.Enum[0]
	case s.Type == "integer":
		return *s.Minimum
	case s.Type == "object" && s.MinProperties != nil:
		return s.Examples[0] // which of the members it needs is told in words
	case s.Type == "object":
		return needed(s)
	}
	return "a"
}

// needed are the members that an object cannot be without.
func needed(s *schema) object {
	out := object{}
	for _, name := range s.Required {
		out[name] = least(s.Properties[name])
	}
	return out
}

func TestTheErrorsAreDescribed(t *testing.T) {
	d := described(t)
	by := map[int][]string{}
	for _, op := range d.operations {
		for status, r := range op.Responses {
			if n, err := strconv.Atoi(status); err != nil {
				t.Errorf("%s: %s is no status", op.ID, status)
			} else if n >= 400 {
				by[n] = append(by[n], r.codes()...)
			}
		}
	}
	for n := range by {
		slices.Sort(by[n])
		by[n] = slices.Compact(by[n])
	}

	// What a failure is answered with is decided by the server's own code.
	s := &Server{Log: slog.New(slog.DiscardHandler)}
	answered := map[int][]string{http.StatusUnauthorized: {string(unauthorized)}, http.StatusForbidden: {string(forbidden)}}
	fails := []error{crawls.ErrEnded, crawls.ErrTooMany, monitors.ErrPaused, errBusy, noCrawl(store.ErrNotFound), noMonitor(store.ErrNotFound), noSession(store.ErrNotFound), untaken(monitors.ErrNoDestination), untaken(&notify.Error{Reason: "why"}), missing{unknownChange, ""}, missing{unknownCursor, ""}, errors.New("a mistake")}
	for _, code := range constants(t, "../failure", "InvalidRequest") {
		if code := failure.Code(code); code != failure.Robots { // It is a page's of a crawl only.
			fails = append(fails, failure.New(code, ""))
		}
	}
	for _, err := range fails {
		got := httptest.NewRecorder()
		s.fail(got, httptest.NewRequest("GET", "/", nil), err)
		var body object
		if err := json.Unmarshal(got.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		answered[got.Code] = append(answered[got.Code], why(body)["code"].(string))
	}
	same(t, "the statuses of errors", slices.Collect(maps.Keys(by)), slices.Collect(maps.Keys(answered)))
	for status, codes := range answered {
		same(t, "the codes with "+strconv.Itoa(status), by[status], codes)
	}
}

// home is where the documents that a description links to are read.
const home = "https://github.com/gotry-io/webb/blob/main/"

var (
	link    = regexp.MustCompile(`\]\(([^)]*)\)`)
	quoted  = regexp.MustCompile("`([^`]*)`")
	divider = regexp.MustCompile(`^\|[-| ]+\|$`)
)

// A table is one of a document: its rows by the names of its columns, a row's first cell
// being what it is about. The links in it lead to where the documents are read.
type table struct {
	below string
	head  []string
	rows  [][]string
}

func tables(t *testing.T, path string) []table {
	t.Helper()
	var out []table
	below, inside := "", false
	for _, text := range strings.Split(read(t, "../../"+path), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimLeft(text, "#"), " "); ok && strings.HasPrefix(text, "#") {
			below = name
		}
		if !strings.HasPrefix(text, "|") {
			inside = false
			continue
		}
		if divider.MatchString(text) {
			continue
		}
		text = link.ReplaceAllStringFunc(text, func(m string) string {
			to := m[2 : len(m)-1]
			switch {
			case strings.HasPrefix(to, "#"):
				to = home + path + to
			case !strings.Contains(to, "://"):
				file, part, _ := strings.Cut(to, "#")
				to = home + filepath.ToSlash(filepath.Join(filepath.Dir(path), file))
				if part != "" {
					to += "#" + part
				}
			}
			return "](" + to + ")"
		})
		var cells []string
		for _, c := range strings.Split(strings.Trim(text, "|"), "|") {
			cells = append(cells, strings.TrimSpace(c))
		}
		if !inside {
			out = append(out, table{below: below, head: cells})
			inside = true
			continue
		}
		last := &out[len(out)-1]
		last.rows = append(last.rows, cells)
	}
	return out
}

// names are the words that a cell has in code.
func names(cell string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(cell, -1) {
		out = append(out, m[1])
	}
	return out
}

// TestTheDocumentsAreRepeated holds the meanings to those of the design documents.
func TestTheDocumentsAreRepeated(t *testing.T) {
	d := described(t)
	requests := map[string]string{"Reading a page": "ScrapeRequest", "Reading many pages": "CrawlRequest", "Monitoring": "MonitorRequest"}
	seen := 0
	for _, table := range tables(t, "docs/design/api.md") {
		switch table.head[0] {
		case "Option":
			seen++
			s := d.whole(&schema{Ref: "#/components/schemas/" + requests[table.below]})
			for _, row := range table.rows {
				about := names(row[0])
				for _, name := range about {
					p := s.Properties[name]
					if p == nil {
						t.Errorf("api.md has the option %s of %s, and the description does not", name, table.below)
						continue
					}
					if value := names(row[1]); value != nil && row[1] == "`"+value[0]+"`" && (p.Default == nil || !equal(p.Default, jsontext.Value(value[0]))) {
						t.Errorf("%s: api.md has the default %s, and the description %s", name, row[1], p.Default)
					}
					if len(about) == 1 && !strings.HasPrefix(p.Description, row[2]) {
						t.Errorf("%s is described as %q, and api.md begins with %q", name, p.Description, row[2])
					}
				}
			}
		case "Field":
			seen++
			var has []string
			for _, row := range table.rows {
				has = append(has, names(row[0])...)
			}
			for name := range d.Parts.Schemas["Page"].Properties {
				if !slices.Contains(has, name) {
					t.Errorf("api.md does not have the member %s of a page", name)
				}
			}
			for _, name := range has {
				if d.Parts.Schemas["Page"].Properties[name] == nil {
					t.Errorf("api.md has the member %s of a page, and the description does not", name)
				}
			}
		case "Status":
			seen++
			for _, row := range table.rows {
				for _, code := range names(row[1]) {
					if code == string(unknownRoute) {
						continue // of no operation
					}
					found := false
					for _, op := range d.operations {
						r := op.Responses[row[0]]
						found = found || r != nil && slices.Contains(r.codes(), code)
					}
					if !found {
						t.Errorf("api.md has the code %s with %s, and the description does not", code, row[0])
					}
				}
			}
		}
	}
	for _, table := range tables(t, "docs/design/reading.md") {
		if of := map[string]string{"Failures": "FailureCode", "Warnings": "WarningCode"}[table.below]; of != "" {
			seen++
			for _, row := range table.rows {
				if says := "- " + row[0] + ": " + row[1]; !strings.Contains(d.Parts.Schemas[of].Description, says+"\n") {
					t.Errorf("a code is not described as in reading.md: %s", says)
				}
			}
		}
	}
	if seen != 7 {
		t.Errorf("%d tables were compared, not 7", seen)
	}
	text := read(t, "../../docs/design/api.md")
	for _, name := range []string{"ScrapeRequest", "MapRequest", "CrawlRequest", "MonitorRequest"} {
		for option := range d.whole(&schema{Ref: "#/components/schemas/" + name}).Properties {
			if !strings.Contains(text, "`"+option+"`") {
				t.Errorf("api.md does not name the option %s of %s", option, name)
			}
		}
	}
	for _, m := range link.FindAllStringSubmatch(string(openAPI), -1) {
		if path, ok := strings.CutPrefix(m[1], home); ok {
			path, part, _ := strings.Cut(path, "#")
			if text := strings.ToLower(read(t, "../../"+path)); part != "" && !strings.Contains(strings.NewReplacer("`", "", "'", "", ".", "", ",", "", "[", "", "]", "").Replace(text), "# "+strings.ReplaceAll(part, "-", " ")+"\n") {
				t.Errorf("%s has no part %s", path, part)
			}
		}
	}
}

// TestTheNumbersInWordsAreTrue checks the limits that are told in sentences.
func TestTheNumbersInWordsAreTrue(t *testing.T) {
	d := described(t)
	for _, test := range []struct{ in, says string }{
		{d.Info.Description, fmt.Sprintf("at most %d MB", maxBody>>20)},
		{d.Info.Description, fmt.Sprintf("reads %d pages and maps at a time", maxAtOnce)},
		{d.operations["GET /v1/crawls"].Description, fmt.Sprintf("%d at a time", maxCrawls)},
		{d.operations["GET /v1/crawls/{id}/pages"].Description, fmt.Sprintf("up to %d MB", maxAnswer>>20)},
		{d.operations["GET /v1/monitors"].Description, fmt.Sprintf("%d at a time", maxMonitors)},
		{strings.ReplaceAll(d.operations["GET /v1/monitors/{name}/pages"].Description, ",", ""), fmt.Sprintf("%d at a time", maxWatched)},
		{d.operations["GET /v1/changes"].Description, fmt.Sprintf("up to %d MB", maxAnswer>>20)},
		{d.operations["GET /v1/crawls/{id}"].Parameters[1].Description, fmt.Sprintf("up to `%q`", wire.Duration(maxWait))},
		{d.operations["GET /v1/changes"].Parameters[3].Description, fmt.Sprintf("up to `%q`", wire.Duration(maxWait))},
		{d.operations["GET /v1/changes.atom"].Description, fmt.Sprintf("at most %d", monitors.MaxFed)},
		{strings.ReplaceAll(d.operations["GET /v1/sessions"].Description, ",", ""), fmt.Sprintf("at most %d", store.MaxSessions)},
		{d.Parts.Schemas["Crawl"].Properties["expires_at"].Description, fmt.Sprintf("%d hours after", int(crawls.Kept.Hours()))},
	} {
		if !strings.Contains(test.in, test.says) {
			t.Errorf("%q does not say %q", test.in, test.says)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// same compares two lists that may be in any order and hold something twice.
func same[T cmp.Ordered](t *testing.T, what string, described, is []T) {
	t.Helper()
	slices.Sort(described)
	slices.Sort(is)
	if described, is = slices.Compact(described), slices.Compact(is); !slices.Equal(described, is) {
		t.Errorf("%s are described as %v, and are %v", what, described, is)
	}
}
