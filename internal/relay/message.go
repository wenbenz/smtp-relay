package relay

import (
	"bytes"
	"net/mail"
	"slices"
	"strings"
)

// setFrom replaces all From headers with one, and leaves the rest untouched.
func setFrom(msg []byte, name, address string) []byte {
	from := mail.Address{Name: name, Address: address}
	out := slices.Grow([]byte("From: "+from.String()+"\r\n"), len(msg))

	inBody := false
	drop := true // so that a leading continuation can't extend the new From
	for line := range bytes.Lines(msg) {
		switch {
		case inBody:
		case isBlank(line):
			inBody, drop = true, false
		case isContinuation(line): // shares the fate of the line before
		default:
			drop = isFrom(line)
		}
		if !drop {
			out = append(out, line...)
		}
	}
	return out
}

func isBlank(line []byte) bool { return len(bytes.TrimRight(line, "\r\n")) == 0 }

func isContinuation(line []byte) bool { return line[0] == ' ' || line[0] == '\t' }

func isFrom(line []byte) bool {
	name, _, _ := strings.Cut(string(line), ":")
	return strings.EqualFold(strings.TrimSpace(name), "From")
}
