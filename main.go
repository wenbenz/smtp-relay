// Accepts mail without a login and passes it on to one SMTP server, adding
// that server's login and, where the mail has none, a sender.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/mail"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"go.yaml.in/yaml/v3"
)

type config struct {
	Port            int           `yaml:"port"`
	MaxSessions     int           `yaml:"maxSessions"`
	MaxRecipients   int           `yaml:"maxRecipients"`
	MaxMessageBytes int64         `yaml:"maxMessageBytes"`
	Timeout         time.Duration `yaml:"timeout"`
	Senders         []sender      `yaml:"senders"`
}

// sender is the identity given to all mail that arrives on its port.
type sender struct {
	Port  int    `yaml:"port"`
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

var defaults = config{
	Port:            2525,
	MaxSessions:     10,
	MaxRecipients:   50,
	MaxMessageBytes: 5 << 20,
	Timeout:         time.Minute,
}

type credentials struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	From     string `yaml:"from"`
	Name     string `yaml:"name"`
}

type relay struct {
	config
	creds credentials
	roots *x509.CertPool // nil means the system's
}

type session struct {
	*relay
	client net.Addr
	sender *sender // nil on the main port
	slots  chan struct{}
	from   string
	to     []string
}

func (s *session) Reset() { s.from, s.to = "", nil }

func (s *session) Logout() error {
	<-s.slots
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
	from, msg, err := s.fillSender(r)
	if err != nil {
		return err
	}
	err = s.send(from, msg)
	log.Printf("%s: %d recipients, %d bytes, error: %v", s.client, len(s.to), len(msg), err)
	var reply *smtp.SMTPError
	if err != nil && !errors.As(err, &reply) {
		return &smtp.SMTPError{Code: 451, EnhancedCode: smtp.EnhancedCode{4, 4, 0}, Message: "Mail server unavailable"}
	}
	return err
}

// fillSender returns the envelope sender and the message. On a sender's port
// both get that sender. Otherwise a missing address is taken from the other of
// envelope and From header, then from the credentials.
func (s *session) fillSender(r io.Reader) (string, []byte, error) {
	br := bufio.NewReader(r)
	header, err := textproto.ReadHeader(br)
	if err != nil {
		return "", nil, err
	}
	value := strings.TrimSpace(header.Get("From"))
	incomplete := value == "" || value == "<>"
	from := &mail.Address{}
	// A From that doesn't parse, such as a list, is left for the server to judge.
	if parsed, err := mail.ParseAddress(value); err == nil {
		from, incomplete = parsed, parsed.Name == ""
	}
	envelope := cmp.Or(s.from, from.Address, s.creds.From)
	if s.sender != nil {
		envelope = s.sender.Email
		from = &mail.Address{Name: s.sender.Name, Address: envelope}
		header.Set("From", from.String())
	} else if incomplete {
		from = &mail.Address{Name: s.creds.Name, Address: cmp.Or(from.Address, envelope)}
		header.Set("From", from.String())
	}
	var msg bytes.Buffer
	if err := textproto.WriteHeader(&msg, header); err != nil {
		return "", nil, err
	}
	_, err = msg.ReadFrom(br)
	return envelope, msg.Bytes(), err
}

func (s *session) send(from string, msg []byte) error {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(s.creds.Host, strconv.Itoa(s.creds.Port)), s.Timeout)
	if err != nil {
		return err
	}
	defer time.AfterFunc(s.Timeout, func() { conn.Close() }).Stop()
	c, err := smtp.NewClientStartTLS(conn, &tls.Config{ServerName: s.creds.Host, RootCAs: s.roots})
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Auth(sasl.NewPlainClient("", s.creds.Username, s.creds.Password)); err != nil {
		return errors.New("login failed: " + err.Error())
	}
	if err := c.SendMail(from, s.to, bytes.NewReader(msg)); err != nil {
		return err
	}
	c.Quit()
	return nil
}

func (r *relay) server() *smtp.Server {
	slots := make(chan struct{}, r.MaxSessions)
	s := smtp.NewServer(smtp.BackendFunc(func(c *smtp.Conn) (smtp.Session, error) {
		select {
		case slots <- struct{}{}:
			sess := &session{relay: r, client: c.Conn().RemoteAddr(), slots: slots}
			port := c.Conn().LocalAddr().(*net.TCPAddr).Port
			if i := slices.IndexFunc(r.Senders, func(s sender) bool { return s.Port == port }); i >= 0 {
				sess.sender = &r.Senders[i]
			}
			return sess, nil
		default:
			return nil, &smtp.SMTPError{Code: 421, EnhancedCode: smtp.EnhancedCode{4, 7, 0}, Message: "Too many connections"}
		}
	}))
	s.Domain = "smtp-relay"
	s.MaxRecipients = r.MaxRecipients
	s.MaxMessageBytes = r.MaxMessageBytes
	s.ReadTimeout = r.Timeout
	s.WriteTimeout = r.Timeout
	return s
}

// load reads the credentials and, if its path isn't empty, the config.
func load(configPath, credentialsPath string) (*relay, error) {
	r := &relay{config: defaults}
	if configPath != "" {
		if err := decode(configPath, &r.config); err != nil {
			return nil, err
		}
	}
	for _, s := range r.Senders {
		if s.Port == 0 || s.Name == "" || s.Email == "" {
			return nil, fmt.Errorf("%s: senders need a port, name and email", configPath)
		}
	}
	if err := decode(credentialsPath, &r.creds); err != nil {
		return nil, err
	}
	c := r.creds
	if c.Host == "" || c.Port == 0 || c.Username == "" || c.Password == "" || c.From == "" {
		return nil, fmt.Errorf("%s: host, port, username, password and from are required", credentialsPath)
	}
	return r, nil
}

func decode(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err := d.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func main() {
	configPath := flag.String("config", "", "optional config YAML")
	credentialsPath := flag.String("credentials", "credentials.yaml", "SMTP server credentials YAML")
	flag.Parse()
	r, err := load(*configPath, *credentialsPath)
	if err != nil {
		log.Fatal(err)
	}
	ports := []int{r.Port}
	for _, s := range r.Senders {
		ports = append(ports, s.Port)
	}
	server, failed := r.server(), make(chan error)
	for _, port := range ports {
		l, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("listening on %s", l.Addr())
		go func() { failed <- server.Serve(l) }()
	}
	log.Fatal(<-failed)
}
