package notify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/fetch"
)

// mail hands a message to the destination's mail server.
func (s *Sender) mail(ctx context.Context, to Destination, m Message) *Error {
	body, err := compose(to, m, s.client.Clock().Now())
	if err != nil {
		return &Error{Reason: "the message cannot be written as an email: " + err.Error(), Final: true}
	}
	ctx, cancel := context.WithTimeout(ctx, s.mailTime)
	defer cancel()
	conn, err := s.by(to).Dial(ctx, to.at().Host)
	if err != nil {
		return unsent(err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	if err := s.talk(ctx, &brief{conn, maxTalk}, to, body); err != nil {
		if answer, ok := errors.AsType[*textproto.Error](err); ok {
			return &Error{Reason: fmt.Sprintf("%s answered %d %s", to.host, answer.Code, answer.Msg), Final: answer.Code >= 500}
		}
		if _, ok := errors.AsType[tls.RecordHeaderError](err); ok && to.tls {
			return &Error{Reason: to.host + " speaks TLS only once connected at this port, which smtp:// is for"}
		}
		if errors.Is(err, errNoTLS) {
			return &Error{Reason: to.host + " " + err.Error()}
		}
		return unsent(fetch.Broken(ctx, to.host, err))
	}
	return nil
}

// maxTalk is how much a mail server may say in one exchange, in bytes.
const maxTalk = 1 << 20

// A brief connection ends when its host has said so many bytes.
type brief struct {
	net.Conn
	left int
}

func (c *brief) Read(b []byte) (int, error) {
	if c.left <= 0 {
		return 0, errors.New("it says more than a mail server has to say")
	}
	n, err := c.Conn.Read(b[:min(len(b), c.left)])
	c.left -= n
	return n, err
}

var errNoTLS = errors.New("offers no TLS, without which a password is not sent")

// talk speaks SMTP over a connection until the server has taken the message.
func (s *Sender) talk(ctx context.Context, conn net.Conn, to Destination, body []byte) error {
	trust := &tls.Config{ServerName: to.host, RootCAs: s.roots}
	if to.tls {
		over := tls.Client(conn, trust)
		if err := over.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = over
	}
	c, err := smtp.NewClient(conn, to.host)
	if err != nil {
		return err
	}
	if err := c.Hello(domain(to)); err != nil {
		return err
	}
	if !to.tls {
		if offered, _ := c.Extension("STARTTLS"); offered {
			// Without a password to protect, the server might as well offer no TLS, so its
			// certificate decides nothing.
			trust.InsecureSkipVerify = to.login == nil
			if err := c.StartTLS(trust); err != nil {
				return err
			}
		} else if to.login != nil {
			return errNoTLS
		}
	}
	if to.login != nil {
		password, _ := to.login.Password()
		if err := c.Auth(smtp.PlainAuth("", to.login.Username(), password, to.host)); err != nil {
			return err
		}
	}
	if err := c.Mail(to.from.Address); err != nil {
		return err
	}
	for _, a := range to.to {
		if err := c.Rcpt(a.Address); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	c.Quit() // the message is the server's now, whatever it says to this
	return nil
}

// domain is the sender's, by which webb greets a mail server.
func domain(to Destination) string {
	return to.from.Address[strings.LastIndexByte(to.from.Address, '@')+1:]
}

// compose writes a message as an email, as plain text and as HTML.
func compose(to Destination, m Message, now time.Time) ([]byte, error) {
	var b strings.Builder
	parts := multipart.NewWriter(&b)
	var all []string
	for _, a := range to.to {
		all = append(all, a.String())
	}
	for _, h := range [][2]string{
		{"From", to.from.String()},
		{"To", strings.Join(all, ",\r\n ")},
		{"Subject", subject(m.title())},
		{"Date", now.Format("Mon, 02 Jan 2006 15:04:05 -0700")},
		{"Message-ID", "<" + m.id() + "@" + domain(to) + ">"},
		{"Auto-Submitted", "auto-generated"}, // so that no one's absence answers
		{"MIME-Version", "1.0"},
		{"Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()})},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	plain := write(m.body(characters(asPlain), emailLimit), asPlain) + "\n"
	page := "<!DOCTYPE html>\n<div style=\"white-space: pre-wrap\">" + write(m.body(characters(asHTML), emailLimit), asHTML) + "</div>\n"
	if err := quoted(parts, "text/plain", plain); err != nil {
		return nil, err
	}
	if m.Picture == nil {
		if err := quoted(parts, "text/html", page); err != nil {
			return nil, err
		}
	} else if err := pictured(parts, page, m.Picture); err != nil {
		return nil, err
	}
	err := parts.Close()
	return []byte(b.String()), err
}

// quoted writes a text as a part of an email.
func quoted(to *multipart.Writer, kind, text string) error {
	w, err := to.CreatePart(textproto.MIMEHeader{"Content-Type": {kind + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err != nil {
		return err
	}
	q := quotedprintable.NewWriter(w)
	if _, err := q.Write([]byte(text)); err != nil {
		return err
	}
	return q.Close()
}

// pictured writes HTML as a part of an email, with a picture at its end. The two are one
// part, as RFC 2387 has it, in which the HTML names the picture.
func pictured(to *multipart.Writer, page string, p *Picture) error {
	const name = "screenshot@webb"
	var b strings.Builder
	both := multipart.NewWriter(&b)
	if err := quoted(both, "text/html", page+`<p><img src="cid:`+name+`" alt="`+html.EscapeString(p.Says)+`" style="max-width: 100%"></p>`+"\n"); err != nil {
		return err
	}
	w, err := both.CreatePart(textproto.MIMEHeader{
		"Content-Type": {p.Type}, "Content-Transfer-Encoding": {"base64"}, "Content-ID": {"<" + name + ">"},
		"Content-Disposition": {mime.FormatMediaType("inline", map[string]string{"filename": p.file()})},
	})
	if err != nil {
		return err
	}
	for line := range slices.Chunk(p.Data, 57) { // 76 characters of base64, as many as a line may have
		if _, err := io.WriteString(w, base64.StdEncoding.EncodeToString(line)+"\r\n"); err != nil {
			return err
		}
	}
	if err := both.Close(); err != nil {
		return err
	}
	if w, err = to.CreatePart(textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType("multipart/related", map[string]string{"boundary": both.Boundary(), "type": "text/html"})}}); err != nil {
		return err
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// subject is a title, which is on one line, as a header holds it.
func subject(title string) string {
	// What looks encoded already would be decoded to something else.
	return mime.QEncoding.Encode("utf-8", strings.ReplaceAll(title, "=?", "= ?"))
}
