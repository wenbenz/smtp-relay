package relay

import "testing"

func TestSetFrom(t *testing.T) {
	const rest = "Subject: hi\r\n there\r\n\r\nbody\r\n\r\nFrom: body\r\n"
	msg := " <evil@example.com>\r\nTo: c@example.com\r\nFrom: A\r\n <a@example.com>\r\nfrom : b@example.com\r\n" + rest
	want := "From: \"App\" <app@example.com>\r\nTo: c@example.com\r\n" + rest
	if got := string(setFrom([]byte(msg), "App", "app@example.com")); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
