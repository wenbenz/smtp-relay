// Accepts mail without a login and passes it on to one SMTP server, adding
// that server's login and, where needed, the sender.
package main

import (
	"flag"
	"log"

	"github.com/wenbenz/smtp-relay/internal/config"
	"github.com/wenbenz/smtp-relay/internal/relay"
)

func main() {
	configPath := flag.String("config", "", "optional config YAML")
	credentialsPath := flag.String("credentials", "credentials.yaml", "SMTP server credentials YAML")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	creds, err := config.LoadCredentials(*credentialsPath)
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(relay.New(cfg, creds).ListenAndServe())
}
