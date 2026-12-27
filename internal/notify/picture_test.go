package notify

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// drawing is a picture of more than one line of base64.
var drawing = &Picture{Change: 1024, Data: []byte(strings.Repeat("\x89PNG\r\n.\r\n\x00", 30)), Type: "image/png", Says: `Before "and" after`}

func withPicture(m Message) Message {
	m.Picture = drawing
	return m
}

// A taken request is one that a service was sent, with the parts of its form.
type taken struct {
	path          string
	query, fields url.Values
	header        http.Header
	body          []byte
	files         map[string]string // by the names of their fields: name, type and content
}

// taker answers requests one after the other with these statuses, the last one again and
// again, and keeps what it was sent.
func taker(t *testing.T, statuses ...int) (*httptest.Server, *[]taken) {
	t.Helper()
	var all []taken
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got := taken{path: r.URL.Path, query: r.URL.Query(), header: r.Header, body: body, fields: url.Values{}, files: map[string]string{}}
		if kind, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
			parts := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
			for {
				p, err := parts.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Error(err)
					break
				}
				content, _ := io.ReadAll(p)
				if p.FileName() == "" {
					got.fields.Set(p.FormName(), string(content))
				} else {
					got.files[p.FormName()] = p.FileName() + " " + p.Header.Get("Content-Type") + " " + string(content)
				}
			}
		}
		status := statuses[min(len(all), len(statuses)-1)]
		all = append(all, got)
		w.WriteHeader(status)
		fmt.Fprint(w, "{}")
	}))
	t.Cleanup(s.Close)
	return s, &all
}

func TestAPictureInTelegram(t *testing.T) {
	s, sent := taker(t, 200)
	to := at(t, services["telegram"]).instead(s)
	send(t, to, withPicture(changed))
	g := (*sent)[0]
	if g.path != "/bot"+bot+"/sendPhoto" || g.fields.Get("chat_id") != "-1001234567890" || g.fields.Get("parse_mode") != "HTML" {
		t.Errorf("sent %v to %s", g.fields, g.path)
	}
	if caption := g.fields.Get("caption"); !strings.HasPrefix(caption, "<b>pricing: Plans ") || !strings.HasSuffix(caption, "+ $25 @someone</code></pre>") || strings.Contains(caption, "The picture shows") {
		t.Errorf("its caption is %s", caption)
	}
	if g.files["photo"] != "screenshot.png image/png "+string(drawing.Data) {
		t.Errorf("its photo is %q", g.files["photo"])
	}
	m := long(1)
	m.Picture = drawing
	send(t, to, m)
	if n := utf16Len((*sent)[1].fields.Get("caption")); n > captionLimit || n < captionLimit*8/10 {
		t.Errorf("a long caption has %d characters", n)
	}
}

func TestAPictureInDiscord(t *testing.T) {
	s, sent := taker(t, 200)
	send(t, at(t, services["discord"]).instead(s), withPicture(changed))
	g := (*sent)[0]
	var payload struct {
		Content string `json:"content"`
		Embeds  []struct {
			Description string `json:"description"`
			Image       struct {
				URL string `json:"url"`
			} `json:"image"`
		} `json:"embeds"`
		Mentions map[string][]string `json:"allowed_mentions"`
	}
	if err := json.Unmarshal([]byte(g.fields.Get("payload_json")), &payload); err != nil {
		t.Fatal(err)
	}
	if e := payload.Embeds[0]; e.Image.URL != "attachment://screenshot.png" || !strings.Contains(e.Description, "+ $25 @someone") || payload.Content == "" || payload.Mentions["parse"] == nil {
		t.Errorf("sent %+v", payload)
	}
	if g.files["files[0]"] != "screenshot.png image/png "+string(drawing.Data) || g.query.Get("wait") != "true" || g.query.Get("thread_id") != "5" {
		t.Errorf("its file is %q, sent to %v", g.files["files[0]"], g.query)
	}
}

func TestAPictureInNtfy(t *testing.T) {
	s, sent := taker(t, 200)
	to := at(t, services["ntfy"]).instead(s)
	jpeg := *drawing
	jpeg.Type = "image/jpeg"
	m := changed
	m.Picture = &jpeg
	send(t, to, m)
	g := (*sent)[0]
	want := url.Values{"filename": {"screenshot.jpeg"}, "title": {changed.title()}, "click": {"https://example.com/pricing"},
		"message": {"https://example.com/pricing · 1 Dec 2026, 10:00 CET\n- $20 <b>\n+ $25 @someone"}}
	if g.path != "/s3cret-topic" || g.query.Encode() != want.Encode() || string(g.body) != string(drawing.Data) || g.header.Get("Content-Type") != "image/jpeg" || g.header.Get("Authorization") != "Basic bWU6czNjcmV0" {
		t.Errorf("sent to %s with %v and %v:\n%v, want\n%v", g.path, g.header, len(g.body), g.query, want)
	}
	// Common servers take an address of 8,192 bytes, whatever the script of the page.
	for _, text := range []string{"+ short words of a page\n", "+ 价格从每月二十元改为每月二十五元\n"} {
		m := long(1)
		m.Picture, m.Changes[0].Text = drawing, strings.Repeat(text, 1000)
		m.Changes[0].Title = strings.Repeat("价", 200)
		send(t, to, m)
		g := (*sent)[len(*sent)-1]
		if n := len(g.query.Encode()); n > 7000 || len(g.query.Get("message")) > ntfyLimit || !strings.HasSuffix(g.query.Get("message"), "… (shortened)") || strings.Count(g.query.Get("message"), text) < 5 {
			t.Errorf("a long message has %d bytes: %s", n, g.query.Get("message"))
		}
	}
}

func TestAPictureByWayOfApprise(t *testing.T) {
	s, sent := taker(t, 200)
	send(t, at(t, services["apprise"]).instead(s), withPicture(changed))
	g := (*sent)[0]
	want := url.Values{"title": {changed.title()}, "type": {"info"}, "format": {"text"}, "tag": {"phone"}, "body": {"https://example.com/pricing · 1 Dec 2026, 10:00 CET\n- $20 <b>\n+ $25 @someone"}}
	if g.path != "/notify/s3cret-key" || g.fields.Encode() != want.Encode() || g.header.Get("Accept") != "application/json" {
		t.Errorf("sent to %s: %v, want %v", g.path, g.fields, want)
	}
	if g.files["attach"] != "screenshot.png image/png "+string(drawing.Data) {
		t.Errorf("its file is %q", g.files["attach"])
	}
}

func TestAPictureInAnEmail(t *testing.T) {
	s := newMailServer(t, &mailServer{tls: true})
	if r := s.send(t, "smtps://"+withLogin, withPicture(changed)); outcome(r) != delivered {
		t.Fatalf("%+v\n%s", r, s.said())
	}
	m, err := mail.ReadMessage(strings.NewReader(s.data))
	if err != nil {
		t.Fatal(err)
	}
	open := func(from io.Reader, kind, want string) *multipart.Reader {
		t.Helper()
		is, params, err := mime.ParseMediaType(kind)
		if err != nil || is != want {
			t.Fatalf("%s, want %s: %v", kind, want, err)
		}
		return multipart.NewReader(from, params["boundary"])
	}
	next := func(r *multipart.Reader, kind string) *multipart.Part {
		t.Helper()
		p, err := r.NextRawPart()
		if err != nil || !strings.HasPrefix(p.Header.Get("Content-Type"), kind) {
			t.Fatalf("%v, want %s: %v", p, kind, err)
		}
		return p
	}
	all := open(m.Body, m.Header.Get("Content-Type"), "multipart/alternative")
	next(all, "text/plain")
	related := next(all, "multipart/related")
	both := open(related, related.Header.Get("Content-Type"), "multipart/related")
	html, err := io.ReadAll(quotedprintable.NewReader(next(both, "text/html")))
	if err != nil || !strings.Contains(string(html), "+ $25 @someone</code></pre></div>\r\n<p><img src=\"cid:screenshot@webb\" alt=\"Before &#34;and&#34; after\"") {
		t.Errorf("the page is %s: %v", html, err)
	}
	p := next(both, "image/png")
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
	if err != nil || string(data) != string(drawing.Data) || p.Header.Get("Content-ID") != "<screenshot@webb>" || p.Header.Get("Content-Disposition") != "inline; filename=screenshot.png" {
		t.Errorf("the picture is %q, %v: %v", data, p.Header, err)
	}
	for _, r := range []*multipart.Reader{both, all} {
		if _, err := r.NextRawPart(); err != io.EOF {
			t.Errorf("another part: %v", err)
		}
	}
	for line := range strings.Lines(s.data) {
		if len(line) > 1000 {
			t.Errorf("a line of %d bytes, which no mail server has to take", len(line))
		}
	}
}

// Who gets several changes is told which one the picture shows.
func TestWhichChangeThePictureShows(t *testing.T) {
	m := several()
	m.Picture = &Picture{Change: 8, Type: "image/png"}
	text := write(m.body(bytes(asPlain), ntfyLimit), asPlain)
	if want := "https://example.com/b changed · 1 Dec 2026, 08:59 UTC\nThe picture shows this page.\n+ b"; !strings.Contains(text, want) || strings.Count(text, "The picture") != 1 {
		t.Errorf("%s\nwant\n%s", text, want)
	}
}

func TestAMessageIsNotLostForItsPicture(t *testing.T) {
	for kind := range services {
		to := at(t, services[kind])
		for name, c := range map[string]struct {
			statuses []int
			want     string
			sent     int
		}{
			"taken":                   {[]int{200}, delivered, 1},
			"refused for the picture": {[]int{413, 200}, delivered, 2},
			"refused at all":          {[]int{403}, final, 2},
			"not now":                 {[]int{503}, later, 1},
		} {
			if !to.Shows() {
				continue
			}
			s, sent := taker(t, c.statuses...)
			r := result(t, sender().Send(t.Context(), to.instead(s), withPicture(changed)))
			if outcome(r) != c.want || len(*sent) != c.sent {
				t.Errorf("%s, %s: %+v after %d requests, want %s after %d", kind, name, r, len(*sent), c.want, c.sent)
			}
			if second := (*sent)[1:]; slices.ContainsFunc(second, func(g taken) bool { return g.header.Get("Content-Type") != "application/json" }) {
				t.Errorf("%s, %s: the second request has a picture too", kind, name)
			}
		}
	}
	s := newMailServer(t, &mailServer{tls: true, answers: map[string]string{"DATA": "after 552 too large"}})
	if r := s.send(t, "smtps://"+withLogin, withPicture(changed)); outcome(r) != final || strings.Count(s.said(), "DATA") != 2 || strings.Contains(s.data, "image/png") {
		t.Errorf("a mail server that takes nothing: %+v\n%s", r, s.said())
	}
}
