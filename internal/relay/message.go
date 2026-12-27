package relay

import (
	"bytes"
	"net/mail"
	"strings"
)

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
