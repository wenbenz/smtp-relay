package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/wenbenz/smtp-relay/internal/config"
)

type message struct{ from, body string }

type upstream struct {
	loggedIn bool
	from     string
	got      chan message
}

func (u *upstream) Reset()                   {}
func (u *upstream) Logout() error            { return nil }
func (u *upstream) AuthMechanisms() []string { return []string{sasl.Plain} }

func (u *upstream) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, username, password string) error {
		if username != "user" || password != "pass" {
			return smtp.ErrAuthFailed
		}
		u.loggedIn = true
		return nil
	}), nil
}

func (u *upstream) Mail(from string, _ *smtp.MailOptions) error {
	if !u.loggedIn {
		return smtp.ErrAuthRequired
	}
	u.from = from
	return nil
}

func (u *upstream) Rcpt(to string, _ *smtp.RcptOptions) error {
	if to == "rejected@example.org" {
		return &smtp.SMTPError{Code: 553, EnhancedCode: smtp.EnhancedCode{5, 1, 3}, Message: "no such user"}
	}
	return nil
}

func (u *upstream) Data(r io.Reader) error {
	msg, err := io.ReadAll(r)
	u.got <- message{u.from, string(msg)}
	return err
}

func listen(t *testing.T) net.Listener {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestRelay(t *testing.T) {
	// Borrowed for its certificate, which is valid for 127.0.0.1.
	web := httptest.NewTLSServer(nil)
	defer web.Close()
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())

	got := make(chan message, 1)
	up := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) {
		return &upstream{got: got}, nil
	}))
	up.TLSConfig = &tls.Config{Certificates: web.TLS.Certificates}
	upListener := listen(t)
	go up.Serve(upListener)

	one, two := listen(t), listen(t)
	cfg := config.Default()
	cfg.Senders = []config.Sender{
		{Port: port(one), Name: "One", Email: "one@example.com"},
		{Port: port(two), Name: "Two", Email: "two@example.com"},
	}
	creds := config.Credentials{
		Host: "127.0.0.1", Port: port(upListener),
		Username: "user", Password: "pass",
	}
	start := func(cfg config.Config, creds config.Credentials, roots *x509.CertPool, listeners ...net.Listener) {
		for _, l := range listeners {
			cfg.Senders = append(cfg.Senders, config.Sender{Port: port(l), Name: "App", Email: "app@example.com"})
		}
		r := New(cfg, creds)
		r.roots = roots
		go r.serve(t.Context(), listeners...)
	}
	start(cfg, creds, roots, one, two)

	const to, body = "someone@example.org", "Subject: hi\r\n\r\nbody\r\n"
	sendBody := func(l net.Listener, to, body string) error {
		c, err := smtp.Dial(l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.SendMail("other@example.com", []string{to}, strings.NewReader("From: Other <other@example.com>\r\n"+body))
	}
	send := func(l net.Listener, to string) error { return sendBody(l, to, body) }

	for l, want := range map[net.Listener]message{
		one: {"one@example.com", "From: \"One\" <one@example.com>\r\n" + body},
		two: {"two@example.com", "From: \"Two\" <two@example.com>\r\n" + body},
	} {
		if err := send(l, to); err != nil {
			t.Fatal(err)
		}
		if msg := <-got; msg != want {
			t.Errorf("got %q, want %q", msg, want)
		}
	}

	wantError := func(err error, code int, text string) {
		t.Helper()
		var reply *smtp.SMTPError
		if !errors.As(err, &reply) || reply.Code != code || reply.Message != text {
			t.Errorf("got %v, want %d %s", err, code, text)
		}
	}
	wantError(send(one, "rejected@example.org"), 553, "no such user")

	wantError(sendBody(one, to, "X: a\rFrom: evil@example.com\r\n"+body), 550, "Bare CR not allowed")

	untrusting := listen(t)
	start(cfg, creds, x509.NewCertPool(), untrusting)
	wantError(send(untrusting, to), 451, "Mail server unavailable")

	badLogin := listen(t)
	wrong := creds
	wrong.Password = "wrong"
	start(cfg, wrong, roots, badLogin)
	wantError(send(badLogin, to), 451, "Mail server unavailable")

	full := listen(t)
	cfg.MaxSessions = 1
	start(cfg, creds, roots, full)
	c, err := smtp.Dial(full.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Hello("first"); err != nil {
		t.Fatal(err)
	}
	wantError(send(full, to), 421, "Too many connections")

	stopping := listen(t)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	cfg.Senders = []config.Sender{{Port: port(stopping), Name: "App", Email: "app@example.com"}}
	r := New(cfg, creds)
	r.roots = roots
	stopped := make(chan error)
	go func() { stopped <- r.serve(ctx, stopping) }()
	open, err := smtp.Dial(stopping.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	if err := open.Hello("open"); err != nil {
		t.Fatal(err)
	}
	stop()
	for err == nil { // until it stops accepting connections
		var conn net.Conn
		if conn, err = net.Dial("tcp", stopping.Addr().String()); err == nil {
			conn.Close()
		}
	}
	if err := open.SendMail("", []string{to}, strings.NewReader(body)); err != nil {
		t.Errorf("open connection cut off: %v", err)
	}
	<-got
	open.Close()
	if err := <-stopped; err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

func port(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }
