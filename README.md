# smtp-relay

A small SMTP relay for Kubernetes. It holds the login for one mail server, so the apps that send mail don't have to.

An app sends to the relay without a login. The relay logs in to the server and passes the mail on, with the app's sender address and name. If the mail lacks either, the relay fills it in:

- **Address:** if only one of the envelope and the `From` header has an address, it is used for both. If neither has one, `from` in the credentials is used.
- **Name:** if `From` has no name, `name` in the credentials is used.

## Credentials

Required, passed as `-credentials <file>`. Only `name` is optional.

```yaml
host: smtp.example.com
port: 587
username: user
password: pass
from: no-reply@example.com
name: Example
```

## Config

Optional, passed as `-config <file>`. These are the defaults:

```yaml
port: 2525
maxSessions: 10
maxRecipients: 50
maxMessageBytes: 5242880
timeout: 1m
senders: []
```

Each entry in `senders` has a `port`, `name` and `email`. Mail that arrives on that port is always sent with that name and address, whatever the mail says.

Both files are read at startup only.

## Limits

- **No client login.** Anything that can reach the relay can send, as any address the server accepts. Restrict who can reach it, e.g. with the chart's `networkPolicy`.
- **No TLS from clients.** Mail between the app and the relay is plaintext. The connection to the server always uses STARTTLS with a verified certificate; implicit TLS (port 465) isn't supported. The login uses `AUTH PLAIN`.
- **No queue.** The app gets the server's answer. If the server is down, the app gets a temporary error and has to retry.

## Install

```sh
kubectl create secret generic smtp-login --from-file=credentials.yaml
helm install smtp-relay oci://ghcr.io/wenbenz/charts/smtp-relay -f values.yaml
```

```yaml
existingSecret:
  name: smtp-login
networkPolicy:
  enabled: true
  from:
    - namespaceSelector: {}
      podSelector:
        matchLabels:
          smtp-relay-client: "true"
```

Apps then send to `smtp-relay.<namespace>.svc:2525` with TLS and login turned off. All settings are in [`chart/values.yaml`](chart/values.yaml).

### One identity per app

```yaml
networkPolicy:
  enabled: true
senders:
  - name: Example App
    email: app@example.com
    port: 2526
    source:
      namespace: example
      podLabels:
        app: example
```

Pods matching `source` send to `smtp-relay.<namespace>.svc:2526`, and their mail always goes out as `Example App <app@example.com>`. The NetworkPolicy keeps everyone else off that port, so the cluster's network plugin must enforce NetworkPolicies. Pods are matched by label because policies can't match pod names. Leave out `podLabels` to allow the whole namespace.

### Credentials from OpenBao

With the [External Secrets Operator](https://external-secrets.io), this creates the Secret from an OpenBao entry that has the username and password:

```yaml
apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata:
  name: smtp-login
spec:
  secretStoreRef:
    kind: ClusterSecretStore
    name: openbao
  dataFrom:
    - extract:
        key: path/to/smtp-login
  target:
    template:
      data:
        credentials.yaml: |
          host: smtp.example.com
          port: 587
          username: {{ .username | toJson }}
          password: {{ .password | toJson }}
          from: no-reply@example.com
          name: Example
```

## Release

Push a `v*.*.*` tag. CI publishes the image `ghcr.io/wenbenz/smtp-relay` and the chart `ghcr.io/wenbenz/charts/smtp-relay` with that version.
