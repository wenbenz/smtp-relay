package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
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
	creds := credentials{
		Host: "127.0.0.1", Port: upListener.Addr().(*net.TCPAddr).Port,
		Username: "user", Password: "pass", From: "default@example.com", Name: "Default",
	}
	start := func(cfg config, roots *x509.CertPool) net.Listener {
		l := listen(t)
		go (&relay{config: cfg, creds: creds, roots: roots}).server().Serve(l)
		return l
	}
	listener := start(defaults, roots)

	const to = "someone@example.org"
	send := func(l net.Listener, from, to, header string) error {
		c, err := smtp.Dial(l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.SendMail(from, []string{to}, strings.NewReader(header+"Subject: hi\r\n\r\nbody\r\n"))
	}

	for _, tc := range []struct {
		name, envelope, header   string
		wantEnvelope, wantHeader string
	}{
		{"all given", "a@example.com", "From: App <b@example.com>\r\n", "a@example.com", "From: App <b@example.com>\r\n"},
		{"nothing given", "", "", "default@example.com", "From: \"Default\" <default@example.com>\r\n"},
		{"no name", "a@example.com", "From: b@example.com\r\n", "a@example.com", "From: \"Default\" <b@example.com>\r\n"},
		{"envelope only", "a@example.com", "", "a@example.com", "From: \"Default\" <a@example.com>\r\n"},
		{"header only", "", "From: App <b@example.com>\r\n", "b@example.com", "From: App <b@example.com>\r\n"},
		{"empty From", "", "From: \r\n", "default@example.com", "From: \"Default\" <default@example.com>\r\n"},
		{"list in From", "", "From: b@example.com, c@example.com\r\n", "default@example.com", "From: b@example.com, c@example.com\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := send(listener, tc.envelope, to, tc.header); err != nil {
				t.Fatal(err)
			}
			want := message{tc.wantEnvelope, tc.wantHeader + "Subject: hi\r\n\r\nbody\r\n"}
			if msg := <-got; msg != want {
				t.Fatalf("got %q, want %q", msg, want)
			}
		})
	}

	mapped := listen(t)
	cfg := defaults
	cfg.Senders = []sender{{Port: mapped.Addr().(*net.TCPAddr).Port, Name: "Mapped", Email: "mapped@example.com"}}
	go (&relay{config: cfg, creds: creds, roots: roots}).server().Serve(mapped)
	if err := send(mapped, "a@example.com", to, "From: App <b@example.com>\r\n"); err != nil {
		t.Fatal(err)
	}
	want := message{"mapped@example.com", "From: \"Mapped\" <mapped@example.com>\r\nSubject: hi\r\n\r\nbody\r\n"}
	if msg := <-got; msg != want {
		t.Errorf("on a sender's port: got %q, want %q", msg, want)
	}

	wantCode := func(err error, code int) {
		t.Helper()
		var reply *smtp.SMTPError
		if !errors.As(err, &reply) || reply.Code != code {
			t.Errorf("got %v, want code %d", err, code)
		}
	}
	wantCode(send(listener, "", "rejected@example.org", ""), 553)
	wantCode(send(start(defaults, x509.NewCertPool()), "", to, ""), 451)

	cfg = defaults
	cfg.MaxSessions = 1
	full := start(cfg, roots)
	c, err := smtp.Dial(full.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Hello("first"); err != nil {
		t.Fatal(err)
	}
	wantCode(send(full, "", to, ""), 421)
}

func TestLoad(t *testing.T) {
	write := func(content string) string {
		path := filepath.Join(t.TempDir(), "file.yaml")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	creds := write("{host: smtp.example.com, port: 587, username: user, password: pass, from: a@example.com}")

	r, err := load("", creds)
	if err != nil || !reflect.DeepEqual(r.config, defaults) || r.creds.Host != "smtp.example.com" {
		t.Fatalf("without a config: got %+v, %v", r, err)
	}
	r, err = load(write("{port: 25, timeout: 5s}"), creds)
	if err != nil || r.Port != 25 || r.Timeout != 5*time.Second || r.MaxSessions != defaults.MaxSessions {
		t.Fatalf("with a config: got %+v, %v", r, err)
	}
	if _, err := load(write("prot: 25"), creds); err == nil {
		t.Fatal("misspelled setting accepted")
	}
	if _, err := load(write("senders: [{port: 2526, name: App}]"), creds); err == nil {
		t.Fatal("sender without an email accepted")
	}
	if _, err := load("", write("host: smtp.example.com")); err == nil {
		t.Fatal("incomplete credentials accepted")
	}
}
