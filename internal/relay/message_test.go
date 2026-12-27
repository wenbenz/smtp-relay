package relay

import (
	"testing"

	"github.com/wenbenz/smtp-relay/internal/config"
)

const rest = "Subject: hi\r\n\r\nFrom: body\r\n"

func TestFillSender(t *testing.T) {
	creds := config.Credentials{From: "default@example.com", Name: "Default"}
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
			envelope, msg, err := fillSender(tc.envelope, []byte(tc.header+rest), creds)
			if err != nil {
				t.Fatal(err)
			}
			if envelope != tc.wantEnvelope || string(msg) != tc.wantHeader+rest {
				t.Errorf("got %q, %q", envelope, msg)
			}
		})
	}
}

func TestSetFrom(t *testing.T) {
	msg := " <evil@example.com>\r\nTo: c@example.com\r\nFrom: A\r\n <a@example.com>\r\nfrom : b@example.com\r\n" + rest
	want := "From: \"App\" <app@example.com>\r\nTo: c@example.com\r\n" + rest
	if got := string(setFrom([]byte(msg), "App", "app@example.com")); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
