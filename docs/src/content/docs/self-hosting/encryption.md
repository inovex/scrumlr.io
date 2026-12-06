---
title: Encryption in transit and at rest
description: Encrypt the connections to PostgreSQL, Redis and NATS and protect the data of your Scrumlr instance.
sidebar:
    order: 6
---

Scrumlr stores board contents (notes, column and board names, user names) in PostgreSQL and sends realtime events,
which contain the same contents, through NATS or Redis. This page explains how to encrypt all of these connections and
what you should do as an operator to protect the stored data.

Nothing on this page is enabled by default. Existing installations keep working unchanged.

:::caution
All examples in this repository (Docker Compose, Helm chart, `.env` files) use `sslmode=disable` and plain
`nats://` or Redis connections. They are meant for local development or for services that run on the same host in a
private network. Do not use them as a template for a production setup.
:::

## PostgreSQL

The backend connects to PostgreSQL with the URL from `SCRUMLR_SERVER_DATABASE_URL` (`--database`). TLS is configured
with libpq-style parameters in this URL, interpreted by the Go driver lib/pq. No further option is needed:

```bash
SCRUMLR_SERVER_DATABASE_URL='postgres://scrumlr:password@db.example.com:5432/scrumlr?sslmode=verify-full&sslrootcert=/etc/scrumlr/database-ca/ca.crt'
```

- `sslmode=verify-full` encrypts the connection and verifies both the certificate chain and that the host name in the
  URL matches the server certificate. Use it for every database that is not on the same host.
  `sslmode=require` only encrypts and does not protect against a man in the middle.
- `sslrootcert` points to the CA certificate (PEM) that issued the server certificate, e.g. the CA of your managed
  database offering. Without it lib/pq uses the system trust store. This differs from `psql`/libpq, which falls
  back to `~/.postgresql/root.crt` and fails if it is missing; lib/pq also does not know `sslrootcert=system`.
- If the password contains special characters, URL-encode it.

## Redis

If you use Redis instead of NATS (`SCRUMLR_SERVER_REDIS_HOST`), enable TLS with:

| Flag              | Environment variable           | Description                                                                                           |
|-------------------|--------------------------------|-------------------------------------------------------------------------------------------------------|
| `--redis-tls`     | `SCRUMLR_SERVER_REDIS_TLS`     | Connect with TLS (at least TLS 1.2). The server certificate is verified against the host of the address. |
| `--redis-ca-file` | `SCRUMLR_SERVER_REDIS_CA_FILE` | Optional path to a PEM file with the CA certificates to trust instead of the system trust store.       |

```bash
SCRUMLR_SERVER_REDIS_HOST=redis.example.com:6380
SCRUMLR_SERVER_REDIS_USERNAME=scrumlr
SCRUMLR_SERVER_REDIS_PASSWORD=secret
SCRUMLR_SERVER_REDIS_TLS=true
SCRUMLR_SERVER_REDIS_CA_FILE=/etc/scrumlr/redis-ca/ca.crt
```

The settings apply to both uses of Redis: the message broker and the cache. The backend does not start if the CA file
cannot be read, contains no certificate, or is set without `SCRUMLR_SERVER_REDIS_TLS=true`.
If Redis TLS options are set while NATS is used (or the NATS CA file while Redis is used), the backend logs a warning,
because they have no effect.
Use the host name of the certificate in `SCRUMLR_SERVER_REDIS_HOST`, not an IP address, unless the certificate
contains the IP address.

## NATS

TLS for NATS is enabled with a `tls://` URL in `SCRUMLR_SERVER_NATS_URL` (`--nats`). The server certificate is verified
against the system trust store. With a `nats://` URL, a server that offers or requires TLS can still negotiate it, but
nothing prevents a plain text connection. Only a `tls://` URL or a CA file enforces TLS. If your NATS server uses its
own CA, set `--nats-ca-file`:

| Flag             | Environment variable          | Description                                                                                        |
|------------------|-------------------------------|----------------------------------------------------------------------------------------------------|
| `--nats-ca-file` | `SCRUMLR_SERVER_NATS_CA_FILE` | Optional path to a PEM file with the CA certificates to trust. Setting it enforces TLS for NATS.    |

```bash
SCRUMLR_SERVER_NATS_URL=tls://nats.example.com:4222
SCRUMLR_SERVER_NATS_CA_FILE=/etc/scrumlr/nats-ca/ca.crt
```

The CA file is used by the message broker and the cache. The backend does not start if the file cannot be read or
contains no certificate. Client certificates (mutual TLS) are not supported yet; protect the NATS server with
authentication and network policies.

## Mounting CA certificates

### Docker Compose

Mount the CA files read-only into the backend container and reference them in the environment:

```yaml
services:
  scrumlr-backend:
    volumes:
      - ./certs/database-ca.crt:/etc/scrumlr/database-ca/ca.crt:ro
    environment:
      SCRUMLR_SERVER_DATABASE_URL: "postgres://scrumlr:${POSTGRES_PASSWORD}@db.example.com:5432/scrumlr?sslmode=verify-full&sslrootcert=/etc/scrumlr/database-ca/ca.crt"
```

### Helm

The chart offers `backend.extraVolumes` and `backend.extraVolumeMounts`. Store the CA in a secret or config map and
mount it into the backend:

```yaml
backend:
  secrets:
    databaseUrl: "postgres://scrumlr:password@db.example.com:5432/scrumlr?sslmode=verify-full&sslrootcert=/etc/scrumlr/database-ca/ca.crt"
  env:
    - name: SCRUMLR_SERVER_NATS_CA_FILE
      value: /etc/scrumlr/nats-ca/ca.crt
  config:
    natsUrl: tls://nats.example.com:4222
  extraVolumes:
    - name: database-ca
      secret:
        secretName: scrumlr-database-ca
    - name: nats-ca
      configMap:
        name: scrumlr-nats-ca
  extraVolumeMounts:
    - name: database-ca
      mountPath: /etc/scrumlr/database-ca
      readOnly: true
    - name: nats-ca
      mountPath: /etc/scrumlr/nats-ca
      readOnly: true
```

## Settings encryption key

`SCRUMLR_SETTINGS_ENCRYPTION_KEY` (`--settings-encryption-key`) is a base64 encoded 32 byte key that encrypts secrets
stored in the database, e.g. the client secrets of login providers added in the administration. Generate it with:

```bash
openssl rand -base64 32
```

- Keep the key in a secret store (Kubernetes secret, Vault, password manager), **separate from database backups**.
  Whoever has a backup and the key can read the stored secrets.
- Keep the key as long as you keep backups that need it. Without the key, the stored client secrets cannot be
  decrypted and have to be entered again.
- Use the same key on all backend replicas.

## Protecting stored data

Unless you enable [content encryption](/self-hosting/content-encryption/), Scrumlr stores board contents in
PostgreSQL in plain text. Even with it, only the texts of notes are encrypted. Protecting the database storage and its
backups is the operator's responsibility:

- **Encrypt the volumes** of the database, e.g. with LUKS, an encrypted storage class in Kubernetes, or the encryption
  at rest of your managed database offering.
- **Encrypt backups.** Use a backup tool with repository encryption (e.g. pgBackRest or WAL-G) or encrypt dumps, for
  example `pg_dump scrumlr | age -r <recipient> > scrumlr.sql.age`. WAL archives contain the same data as the database
  and need the same protection.
- **Restrict access to backups** to as few people and systems as possible, and keep the encryption keys of backups
  apart from the backups themselves.
- **Logs and traces:** at debug log level and in OpenTelemetry traces, database queries and therefore contents can
  appear. Restrict access to your log and tracing backends accordingly.

## Encrypting board contents

Scrumlr can encrypt the texts of notes in the database with keys that only the servers hold (opt-in). Setup, key
storage, rotation and runbooks are described in [Encrypting board contents](/self-hosting/content-encryption/).
