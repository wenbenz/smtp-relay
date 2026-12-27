package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func write(t *testing.T, content string) string {
	path := filepath.Join(t.TempDir(), "file.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	c, err := Load("")
	if err != nil || !reflect.DeepEqual(c, Default()) {
		t.Errorf("without a file: got %+v, %v", c, err)
	}
	want := Default()
	want.Port, want.Timeout = 25, 5*time.Second
	c, err = Load(write(t, "{port: 25, timeout: 5s}"))
	if err != nil || !reflect.DeepEqual(c, want) {
		t.Errorf("with a file: got %+v, %v", c, err)
	}
	if _, err := Load(write(t, "prot: 25")); err == nil {
		t.Error("misspelled setting accepted")
	}
	if _, err := Load(write(t, "timeout: 0s")); err == nil {
		t.Error("zero timeout accepted")
	}
	if _, err := Load(write(t, "senders: [{port: 2526, name: App}]")); err == nil {
		t.Error("sender without an email accepted")
	}
}

func TestLoadCredentials(t *testing.T) {
	c, err := LoadCredentials(write(t, "{host: smtp.example.com, port: 587, username: user, password: pass, from: a@example.com}"))
	if err != nil || c.Host != "smtp.example.com" {
		t.Errorf("got %+v, %v", c, err)
	}
	if _, err := LoadCredentials(write(t, "host: smtp.example.com")); err == nil {
		t.Error("incomplete credentials accepted")
	}
}
