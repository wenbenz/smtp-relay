// Package config reads the relay's two YAML files.
package config

import (
	"fmt"
	"os"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Port            int           `yaml:"port"`
	MaxSessions     int           `yaml:"maxSessions"`
	MaxRecipients   int           `yaml:"maxRecipients"`
	MaxMessageBytes int64         `yaml:"maxMessageBytes"`
	Timeout         time.Duration `yaml:"timeout"`
	Senders         []Sender      `yaml:"senders"`
}

// Sender is the identity given to all mail that arrives on its port.
type Sender struct {
	Port  int    `yaml:"port"`
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

// Credentials are the mail server's login, and the sender for mail without one.
type Credentials struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	From     string `yaml:"from"`
	Name     string `yaml:"name"`
}

func Default() Config {
	return Config{
		Port:            2525,
		MaxSessions:     10,
		MaxRecipients:   50,
		MaxMessageBytes: 5 << 20,
		Timeout:         time.Minute,
	}
}

// Load returns the defaults, overridden by the file at path unless that is empty.
func Load(path string) (Config, error) {
	c := Default()
	if path == "" {
		return c, nil
	}
	if err := decode(path, &c); err != nil {
		return c, err
	}
	if c.MaxSessions < 1 || c.Timeout <= 0 {
		return c, fmt.Errorf("%s: maxSessions and timeout must be positive", path)
	}
	for _, s := range c.Senders {
		if s.Port == 0 || s.Name == "" || s.Email == "" {
			return c, fmt.Errorf("%s: senders need a port, name and email", path)
		}
	}
	return c, nil
}

func LoadCredentials(path string) (Credentials, error) {
	var c Credentials
	if err := decode(path, &c); err != nil {
		return c, err
	}
	if c.Host == "" || c.Port == 0 || c.Username == "" || c.Password == "" || c.From == "" {
		return c, fmt.Errorf("%s: host, port, username, password and from are required", path)
	}
	return c, nil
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
