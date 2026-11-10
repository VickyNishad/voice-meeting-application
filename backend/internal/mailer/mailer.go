// Package mailer sends transactional email (invitations, password resets,
// Admin notices). Message bodies may contain single-use links; they are never
// logged.
package mailer

import (
	"context"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Message is a plain-text email.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer sends messages.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// SMTPConfig configures the SMTP mailer.
type SMTPConfig struct {
	Host     string
	Port     int
	From     string
	Username string // optional; when set, PLAIN auth is used (requires TLS except on localhost)
	Password string
}

// SMTP is a minimal SMTP mailer (STARTTLS is negotiated by net/smtp when offered).
type SMTP struct{ cfg SMTPConfig }

// NewSMTP creates an SMTP mailer.
func NewSMTP(cfg SMTPConfig) *SMTP { return &SMTP{cfg: cfg} }

// Send delivers m. Header values are sanitised against header injection.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	to := sanitizeHeader(m.To)
	if to == "" || strings.ContainsAny(to, ",;") {
		return fmt.Errorf("invalid recipient")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", sanitizeHeader(s.cfg.From))
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", sanitizeHeader(m.Subject)))
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(m.Body, "\n", "\r\n"))

	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	var a smtp.Auth
	if s.cfg.Username != "" {
		a = smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
	}
	done := make(chan error, 1)
	go func() { done <- smtp.SendMail(addr, a, s.cfg.From, []string{to}, []byte(b.String())) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func sanitizeHeader(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(s))
}

// Capture records messages in memory (tests and local tooling).
type Capture struct {
	mu   sync.Mutex
	msgs []Message
	Err  error // when set, Send fails with it
}

// Send records m.
func (c *Capture) Send(_ context.Context, m Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Err != nil {
		return c.Err
	}
	c.msgs = append(c.msgs, m)
	return nil
}

// Messages returns a copy of recorded messages.
func (c *Capture) Messages() []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Message(nil), c.msgs...)
}

// Last returns the last message sent to addr, if any.
func (c *Capture) Last(addr string) (Message, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.msgs) - 1; i >= 0; i-- {
		if strings.EqualFold(c.msgs[i].To, addr) {
			return c.msgs[i], true
		}
	}
	return Message{}, false
}
