package relay

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"time"
)

// send passes one message to the mail server.
func (r *Relay) send(from string, to []string, msg []byte) error {
	deadline := time.Now().Add(r.cfg.Timeout)
	dialer := net.Dialer{Deadline: deadline}
	conn, err := dialer.Dial("tcp", net.JoinHostPort(r.creds.Host, strconv.Itoa(r.creds.Port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}

	c, err := r.login(conn)
	if err != nil {
		// Not wrapped: the server's answer to our login isn't one to the client's mail.
		return fmt.Errorf("login failed: %v", err)
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, addr := range to {
		if err := c.Rcpt(addr); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // the server has already accepted the mail
	return nil
}

func (r *Relay) login(conn net.Conn) (*smtp.Client, error) {
	c, err := smtp.NewClient(conn, r.creds.Host)
	if err != nil {
		return nil, err
	}
	if err := c.StartTLS(&tls.Config{ServerName: r.creds.Host, RootCAs: r.roots}); err != nil {
		return nil, err
	}
	return c, c.Auth(smtp.PlainAuth("", r.creds.Username, r.creds.Password, r.creds.Host))
}
