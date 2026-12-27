// Accepts mail without a login and passes it on to one SMTP server, adding
// that server's login and the sender set for the port it arrived on.
package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"

	"github.com/wenbenz/smtp-relay/internal/config"
	"github.com/wenbenz/smtp-relay/internal/relay"
)

func main() {
	configPath := flag.String("config", "config.yaml", "config YAML")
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
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	err = relay.New(cfg, creds).ListenAndServe(ctx)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}
