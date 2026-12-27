package relay

import (
	"bytes"
	"cmp"
	"net/mail"
	"strings"

	"github.com/wenbenz/smtp-relay/internal/config"
)

// fillSender returns the envelope sender and message with any gaps filled. A
// missing address is taken from the other of envelope and From header, then
// from the credentials. A missing name is taken from the credentials.
func fillSender(envelope string, msg []byte, creds config.Credentials) (string, []byte, error) {
	m, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		return "", nil, err
	}
	value := strings.TrimSpace(m.Header.Get("From"))
	from, err := mail.ParseAddress(value)
	if err != nil {
		from = &mail.Address{}
	}
	envelope = cmp.Or(envelope, from.Address, creds.From)
	// Any other From that doesn't parse, such as a list, is left for the server to judge.
	if value == "" || value == "<>" || err == nil && from.Name == "" {
		msg = setFrom(msg, creds.Name, cmp.Or(from.Address, envelope))
	}
	return envelope, msg, nil
}

// setFrom replaces all From headers with one, and leaves the rest untouched.
func setFrom(msg []byte, name, address string) []byte {
	from := mail.Address{Name: name, Address: address}
	out := []byte("From: " + from.String() + "\r\n")
	inFrom := true // a leading continuation line would extend the new From
	for len(msg) > 0 {
		end := bytes.IndexByte(msg, '\n') + 1
		if end == 0 {
			end = len(msg)
		}
		line := msg[:end]
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			break // the body follows
		}
		if line[0] != ' ' && line[0] != '\t' { // not a continuation
			key, _, _ := bytes.Cut(line, []byte(":"))
			inFrom = strings.EqualFold(string(bytes.TrimSpace(key)), "From")
		}
		if !inFrom {
			out = append(out, line...)
		}
		msg = msg[end:]
	}
	return append(out, msg...)
}
