// Package relay accepts mail over SMTP and passes it on to the mail server.
package relay

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"net"
	"net/textproto"
	"slices"
	"strconv"
	"time"

	"github.com/emersion/go-smtp"

	"github.com/wenbenz/smtp-relay/internal/config"
)

// shutdownTimeout is within the 30 seconds Kubernetes gives a pod to stop.
const shutdownTimeout = 25 * time.Second

type Relay struct {
	cfg   config.Config
	creds config.Credentials
	roots *x509.CertPool // nil means the system's
	slots chan struct{}  // one per session, across all ports
}

func New(cfg config.Config, creds config.Credentials) *Relay {
	return &Relay{cfg: cfg, creds: creds, slots: make(chan struct{}, cfg.MaxSessions)}
}

// ListenAndServe serves the main port and every sender's port.
func (r *Relay) ListenAndServe(ctx context.Context) error {
	ports := []int{r.cfg.Port}
	for _, s := range r.cfg.Senders {
		ports = append(ports, s.Port)
	}
	var listeners []net.Listener
	for _, port := range ports {
		l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			return err
		}
		log.Printf("listening on %s", l.Addr())
		listeners = append(listeners, l)
	}
	return r.serve(ctx, listeners...)
}

// serve runs until a listener fails or ctx is done, then lets open connections finish.
func (r *Relay) serve(ctx context.Context, listeners ...net.Listener) error {
	server, failed := r.server(), make(chan error, len(listeners))
	for _, l := range listeners {
		go func() { failed <- server.Serve(l) }()
	}
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return server.Shutdown(ctx)
	}
}

func (r *Relay) server() *smtp.Server {
	s := smtp.NewServer(smtp.BackendFunc(r.newSession))
	s.Domain = "smtp-relay"
	s.MaxRecipients = r.cfg.MaxRecipients
	s.MaxMessageBytes = r.cfg.MaxMessageBytes
	s.ReadTimeout = r.cfg.Timeout
	s.WriteTimeout = r.cfg.Timeout
	return s
}

func (r *Relay) newSession(c *smtp.Conn) (smtp.Session, error) {
	select {
	case r.slots <- struct{}{}:
	default:
		return nil, &smtp.SMTPError{Code: 421, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Too many connections"}
	}
	s := &session{relay: r, client: c.Conn().RemoteAddr()}
	port := c.Conn().LocalAddr().(*net.TCPAddr).Port
	if i := slices.IndexFunc(r.cfg.Senders, func(s config.Sender) bool { return s.Port == port }); i >= 0 {
		s.sender = &r.cfg.Senders[i]
	}
	return s, nil
}

// session is one client's connection.
type session struct {
	relay  *Relay
	client net.Addr
	sender *config.Sender // nil on the main port
	from   string
	to     []string
}

func (s *session) Reset() { s.from, s.to = "", nil }

func (s *session) Logout() error {
	<-s.relay.slots
	return nil
}

func (s *session) Mail(from string, _ *smtp.MailOptions) error {
	s.from = from
	return nil
}

func (s *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	s.to = append(s.to, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	msg, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	// Some servers read a bare CR as a line break, which could hide a second From.
	if bytes.Count(msg, []byte("\r")) != bytes.Count(msg, []byte("\r\n")) {
		return &smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 6, 0}, Message: "Bare CR not allowed"}
	}
	from := s.from
	if s.sender != nil {
		from, msg = s.sender.Email, setFrom(msg, s.sender.Name, s.sender.Email)
	} else if from, msg, err = fillSender(from, msg, s.relay.creds); err != nil {
		return err
	}
	err = s.relay.send(from, s.to, msg)
	log.Printf("%s: %d recipients, %d bytes, error: %v", s.client, len(s.to), len(msg), err)
	return reply(err)
}

// reply passes on the mail server's refusal. Any other failure is temporary.
func reply(err error) error {
	if err == nil {
		return nil
	}
	var answer *textproto.Error
	if errors.As(err, &answer) && answer.Code >= 400 {
		// The message already starts with the server's enhanced code, if it sent one.
		return &smtp.SMTPError{Code: answer.Code, EnhancedCode: smtp.NoEnhancedCode, Message: answer.Msg}
	}
	return &smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 4, 0}, Message: "Mail server unavailable"}
}
