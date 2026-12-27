package notify

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

// A mailServer takes mail as RFC 5321 has it, as much as a client needs.
type mailServer struct {
	addr    string
	roots   *x509.CertPool
	config  *tls.Config
	tls     bool              // from the start
	offers  string            // STARTTLS, or nothing
	answers map[string]string // to a command's first word, instead of its own

	mu       sync.Mutex
	commands []string
	data     string
	secure   bool // whether data came over TLS
}

func newMailServer(t *testing.T, s *mailServer) *mailServer {
	t.Helper()
	// A certificate for 127.0.0.1, which only the test trusts.
	web := httptest.NewTLSServer(nil)
	defer web.Close()
	s.config = &tls.Config{Certificates: web.TLS.Certificates}
	s.roots = x509.NewCertPool()
	s.roots.AddCert(web.Certificate())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.addr = l.Addr().String()
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *mailServer) serve(conn net.Conn) {
	defer func() { conn.Close() }()
	secure := s.tls
	if s.tls {
		conn = tls.Server(conn, s.config)
	}
	in := bufio.NewReader(conn)
	say := func(line string) { fmt.Fprint(conn, line+"\r\n") }
	greeting := "220 mail.example.com"
	if other := s.answers["connect"]; other != "" {
		greeting = other
	}
	say(greeting)
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.mu.Lock()
		s.commands = append(s.commands, line)
		s.mu.Unlock()
		word, _, _ := strings.Cut(line, " ")
		if other := s.answers[word]; other != "" && !strings.HasPrefix(other, "after ") {
			if other == "hang up" {
				return
			}
			say(other)
			continue
		}
		switch word {
		case "EHLO":
			say("250-mail.example.com")
			if s.offers != "" && !secure {
				say("250-" + s.offers)
			}
			say("250 AUTH PLAIN LOGIN")
		case "STARTTLS":
			say("220 go on")
			conn, secure = tls.Server(conn, s.config), true
			in = bufio.NewReader(conn)
		case "AUTH":
			say("235 welcome")
		case "DATA":
			say("354 go on")
			var data strings.Builder
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				data.WriteString(strings.TrimPrefix(line, "."))
			}
			s.mu.Lock()
			s.data, s.secure = data.String(), secure
			s.mu.Unlock()
			if after, ok := strings.CutPrefix(s.answers["DATA"], "after "); ok {
				say(after)
				continue
			}
			say("250 taken")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *mailServer) said() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.commands, "\n")
}

func (s *mailServer) send(t *testing.T, address string, m Message) Error {
	t.Helper()
	from := sender()
	from.roots = s.roots
	return result(t, from.Send(t.Context(), at(t, strings.Replace(address, "HOST", s.addr, 1)), m))
}

const withLogin = "me%40example.com:p%2Fs3cret@HOST/?to=you@example.com,Zo%C3%AB%20<too@example.com>"

func TestMail(t *testing.T) {
	for name, c := range map[string]struct {
		server  *mailServer
		address string
	}{
		"TLS from the start": {&mailServer{tls: true}, "smtps://" + withLogin},
		"STARTTLS":           {&mailServer{offers: "STARTTLS"}, "smtp://" + withLogin},
	} {
		s := newMailServer(t, c.server)
		if r := s.send(t, c.address, changed); outcome(r) != delivered {
			t.Fatalf("%s: %+v\n%s", name, r, s.said())
		}
		login := base64.StdEncoding.EncodeToString([]byte("\x00me@example.com\x00p/s3cret"))
		for _, want := range []string{"EHLO example.com", "AUTH PLAIN " + login, "MAIL FROM:<me@example.com>", "RCPT TO:<you@example.com>\nRCPT TO:<too@example.com>\nDATA", "QUIT"} {
			if !strings.Contains(s.said(), want) {
				t.Errorf("%s: no %s in\n%s", name, want, s.said())
			}
		}
		if !s.secure {
			t.Errorf("%s: the message came without TLS", name)
		}
		m, err := mail.ReadMessage(strings.NewReader(s.data))
		if err != nil {
			t.Fatal(err)
		}
		if to, err := m.Header.AddressList("To"); err != nil || len(to) != 2 || to[1].Name != "Zoë" {
			t.Errorf("%s: to %v, %v", name, m.Header["To"], err)
		}
		if date, err := m.Header.Date(); err != nil || !date.Equal(now) {
			t.Errorf("%s: sent at %v, %v", name, date, err)
		}
		if m.Header.Get("Message-ID") != "<change-5f0c93ae-1024@example.com>" || m.Header.Get("Auto-Submitted") != "auto-generated" || m.Header.Get("Subject") != changed.title() {
			t.Errorf("%s: headers %v", name, m.Header)
		}
		text, html := parts(t, m)
		if want := "https://example.com/pricing · 1 Dec 2026, 10:00 CET\r\n- $20 <b>\r\n+ $25 @someone\r\n"; text != want {
			t.Errorf("%s: the text is\n%q, want\n%q", name, text, want)
		}
		for _, want := range []string{`<a href="https://example.com/pricing">https://example.com/pricing</a> · 1 Dec 2026, 10:00 CET`, "- $20 &lt;b&gt;\r\n+ $25 @someone</code></pre>"} {
			if !strings.Contains(html, want) {
				t.Errorf("%s: no %q in\n%s", name, want, html)
			}
		}
	}
}

func TestATestByMail(t *testing.T) {
	s := newMailServer(t, &mailServer{})
	if r := s.send(t, "smtp://HOST/?from=a@example.com&to=b@example.com", Test(now)); outcome(r) != delivered {
		t.Fatalf("%+v", r)
	}
	m, err := mail.ReadMessage(strings.NewReader(s.data))
	if err != nil {
		t.Fatal(err)
	}
	if text, html := parts(t, m); m.Header.Get("Subject") != "webb: a test message" || !strings.HasPrefix(m.Header.Get("Message-ID"), "<test-") || !strings.HasPrefix(text, "This is a test.") || !strings.Contains(html, ">This is a test.") {
		t.Errorf("%v\n%s\n%s", m.Header, text, html)
	}
}

func parts(t *testing.T, m *mail.Message) (text, html string) {
	t.Helper()
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		t.Fatalf("%s: %v", m.Header.Get("Content-Type"), err)
	}
	r := multipart.NewReader(m.Body, params["boundary"])
	for _, into := range []*string{&text, &html} {
		p, err := r.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(quotedprintable.NewReader(p))
		if err != nil {
			t.Fatal(err)
		}
		*into = string(b)
	}
	if _, err := r.NextRawPart(); err != io.EOF {
		t.Errorf("more than two parts: %v", err)
	}
	return text, html
}

func TestAPageCannotWriteHeaders(t *testing.T) {
	c := changed.Changes[0]
	c.Title, c.Text = "Zoë\r\nBcc: evil@evil.example\r\n\r\nbody "+strings.Repeat("ä", 150), "+ a\n.\nQUIT\r\n.\r\n+ \x00"
	s := newMailServer(t, &mailServer{})
	if r := s.send(t, "smtp://HOST/?from=a@example.com&to=b@example.com", Message{Monitor: "m", Changes: []Change{c}}); outcome(r) != delivered {
		t.Fatalf("%+v", r)
	}
	m, err := mail.ReadMessage(strings.NewReader(s.data))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" || len(m.Header) != 8 {
		t.Errorf("headers %v", m.Header)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || !strings.HasPrefix(subject, "m: Zoë Bcc: evil@evil.example body ä") {
		t.Errorf("the subject is %q, %v", subject, err)
	}
	for line := range strings.SplitSeq(s.data, "\r\n") {
		if len(line) > 998 {
			t.Errorf("a line of %d characters", len(line))
		}
	}
	if text, _ := parts(t, m); !strings.Contains(text, "\r\n.\r\nQUIT\r\n.\r\n") {
		t.Errorf("a line with a dot is missing: %q", text)
	}
	c.Title = "=?UTF-8?Q?a=0D=0ABcc:_b?="
	s.send(t, "smtp://HOST/?from=a@example.com&to=b@example.com", Message{Changes: []Change{c}})
	if m, err := mail.ReadMessage(strings.NewReader(s.data)); err != nil {
		t.Error(err)
	} else if subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); strings.Contains(subject, "\r") {
		t.Errorf("a title that is encoded already is decoded to %q", subject)
	}
}

func TestMailWithoutTLS(t *testing.T) {
	// A relay that asks for no login: with TLS if there is any, whose certificate counts
	// as much as none.
	for name, offers := range map[string]string{"none": "", "a certificate of its own": "STARTTLS"} {
		s := newMailServer(t, &mailServer{offers: offers})
		s.roots = nil
		if r := s.send(t, "smtp://HOST/?from=a@example.com&to=b@example.com", changed); outcome(r) != delivered || s.secure != (offers != "") {
			t.Errorf("%s: %+v, over TLS %t", name, r, s.secure)
		}
	}
	// A password goes over TLS only, to a server that is the one it says.
	for name, c := range map[string]struct {
		server *mailServer
		trust  bool
		scheme string
		want   string
	}{
		"no TLS":                            {&mailServer{}, true, "smtp", "TLS"},
		"TLS once connected":                {&mailServer{offers: "STARTTLS"}, true, "smtps", "smtp://"},
		"a certificate nobody signed":       {&mailServer{offers: "STARTTLS"}, false, "smtp", "certificate"},
		"the same, with TLS from the start": {&mailServer{tls: true}, false, "smtps", "certificate"},
	} {
		s := newMailServer(t, c.server)
		if !c.trust {
			s.roots = nil
		}
		r := s.send(t, c.scheme+"://"+withLogin, changed)
		if outcome(r) != later || !strings.Contains(r.Reason, c.want) || strings.Contains(s.said(), "AUTH") || strings.Contains(s.said(), "MAIL") {
			t.Errorf("%s: %+v\n%s", name, r, s.said())
		}
	}
}

func TestWhatAMailServerAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		answers map[string]string
		want    string
		reason  string
	}{
		"is busy":                     {map[string]string{"connect": "421 come back later"}, later, "421 come back later"},
		"does not know the password":  {map[string]string{"AUTH": "535 5.7.8 wrong password p/s3cret"}, final, "535 5.7.8 wrong password …"},
		"does not know a recipient":   {map[string]string{"RCPT": "550 5.1.1 no such user"}, final, "550 5.1.1 no such user"},
		"wants to see the mail again": {map[string]string{"RCPT": "451 4.7.1 greylisted"}, later, "451 4.7.1 greylisted"},
		"takes no such message":       {map[string]string{"DATA": "after 554 5.7.1 looks like spam"}, final, "554 5.7.1 looks like spam"},
		"hangs up":                    {map[string]string{"MAIL": "hang up"}, later, "127.0.0.1"},
	} {
		s := newMailServer(t, &mailServer{offers: "STARTTLS", answers: c.answers})
		r := s.send(t, "smtp://"+withLogin, changed)
		if outcome(r) != c.want || !strings.Contains(r.Reason, c.reason) || strings.Contains(r.Reason, "s3cret") {
			t.Errorf("a server that %s: %+v, want %s because of %q", name, r, c.want, c.reason)
		}
		if strings.HasPrefix(name, "does not know a") && s.data != "" {
			t.Errorf("some recipients got what others did not")
		}
	}
}

func TestAMailServerThatSaysNothing(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	from := sender()
	from.mailTime = 50 * time.Millisecond
	if r := result(t, from.Send(t.Context(), at(t, "smtp://"+l.Addr().String()+"/?from=a@b.c&to=a@b.c"), changed)); outcome(r) != later || !strings.Contains(r.Reason, "longer than allowed") {
		t.Errorf("%+v", r)
	}
}

func TestAMailServerThatDoesNotStopTalking(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for err == nil {
			_, err = conn.Write(make([]byte, 64<<10))
		}
	}()
	r := result(t, sender().Send(t.Context(), at(t, "smtp://"+l.Addr().String()+"/?from=a@b.c&to=a@b.c"), changed))
	if outcome(r) != later || !strings.Contains(r.Reason, "says more") {
		t.Errorf("%+v", r)
	}
}
