# smtp-relay

A small SMTP relay for Kubernetes. It holds the login for one mail server, so the apps that send mail don't have to.

Each app gets its own port, and sends to it without a login. The relay logs in to the server and passes the mail on with the name and address set for that port, whatever the mail itself says. The chart's NetworkPolicy lets only that app reach the port.

## Install

`credentials.yaml` is the server's login. All fields are required:

```yaml
host: smtp.example.com
port: 587
username: user
password: pass
```

`values.yaml` lists who may send, and as whom:

```yaml
existingSecret:
  name: smtp-login
senders:
  - name: Example App
    email: app@example.com
    port: 2526
    source:
      namespace: example
      podLabels:
        app: example
```

```sh
kubectl create secret generic smtp-login --from-file=credentials.yaml
helm install smtp-relay oci://ghcr.io/wenbenz/charts/smtp-relay -f values.yaml
```

Pods matching `source` then send to `smtp-relay.<namespace>.svc:2526` with TLS and login turned off. Leave out `podLabels` to allow the whole namespace. All settings are in [`chart/values.yaml`](chart/values.yaml).

## Limits

- **The NetworkPolicy is the only access control.** The cluster's network plugin must enforce NetworkPolicies, or anything in the cluster can send.
- **No TLS from clients.** Mail between the app and the relay is plaintext. The connection to the server always uses STARTTLS with a verified certificate; implicit TLS (port 465) isn't supported. The login uses `AUTH PLAIN`.
- **No queue.** The app gets the server's answer. If the server is down, the app gets a temporary error and has to retry.

## Without the chart

The binary takes `-credentials <file>` and `-config <file>`, and reads both at startup only. Only `senders` is required in the config; the rest are the defaults:

```yaml
senders:
  - name: Example App
    email: app@example.com
    port: 2526
maxSessions: 10
maxRecipients: 50
maxMessageBytes: 5242880
timeout: 1m
```

## Release

Push a `v*.*.*` tag. CI publishes the image `ghcr.io/wenbenz/smtp-relay` and the chart `ghcr.io/wenbenz/charts/smtp-relay` with that version.
