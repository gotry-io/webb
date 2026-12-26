package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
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
	conn, err := s.client.Dial(ctx, net.JoinHostPort(to.host, to.port))
	if err != nil {
		return unsent(err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	if err := s.talk(ctx, &brief{conn, maxTalk}, to, body); err != nil {
		if answer, ok := errors.AsType[*textproto.Error](err); ok {
			return &Error{Reason: fmt.Sprintf("%s answered %d %s", to.host, answer.Code, answer.Msg), Final: answer.Code >= 500}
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
	for _, part := range [][2]string{
		{"text/plain", write(m.body(characters(asPlain), emailLimit), asPlain) + "\n"},
		{"text/html", "<!DOCTYPE html>\n<div style=\"white-space: pre-wrap\">" + write(m.body(characters(asHTML), emailLimit), asHTML) + "</div>\n"},
	} {
		w, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {part[0] + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
		if err != nil {
			return nil, err
		}
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(part[1])); err != nil {
			return nil, err
		}
		if err := q.Close(); err != nil {
			return nil, err
		}
	}
	err := parts.Close()
	return []byte(b.String()), err
}

// subject is a title, which is on one line, as a header holds it.
func subject(title string) string {
	// What looks encoded already would be decoded to something else.
	return mime.QEncoding.Encode("utf-8", strings.ReplaceAll(title, "=?", "= ?"))
}
