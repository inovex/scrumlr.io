---
title: Environment Variables
description: A full list of all environment variables that can be used to configure Scrumlr.
sidebar:
    order: 3
---

Full documentation of all environment variables that can be used to configure Scrumlr.

## Frontend

The frontend is a static bundle, so it cannot read environment variables at runtime. Instead the nginx container
translates each `SCRUMLR_*` variable below into a `scrumlr__*` cookie on `/index.html` (with `Max-Age=3600`), and the
client reads those cookies on startup. The one exception is `SCRUMLR_LISTEN_PORT`, which configures nginx itself.

A consequence worth knowing: a cookie value takes precedence over anything baked in at build time, and when a cookie is
absent the client falls back to its own default. See
[Frontend configuration](/dev/frontend/configuration#runtime-configuration-cookies) for the full resolution order.

### Show legal documents

Toggle visibility of cookie policy, privacy policy, and terms & conditions in the footer.
Recommended for public instances.

```ini
SCRUMLR_SHOW_LEGAL_DOCUMENTS=''
```

### Server URL

Override the server address for API calls. This is the URL of the backend server.

```ini
SCRUMLR_SERVER_URL=''
```

### Websocket URL

Override the websocket address for API calls. This is the URL of the backend server but beginning with the `ws` or `wss`
protocol.

```ini
SCRUMLR_WEBSOCKET_URL=''
```

### Frontend Listen Port

The port on which the frontend should listen for incoming connections.

```ini
SCRUMLR_LISTEN_PORT='8080'
```

### Analytics variables

We provide the option to use [Plausible](https://plausible.io) for analytics. If you want to use Plausible, you need to
set the following environment variables.

```ini
SCRUMLR_ANALYTICS_DATA_DOMAIN=''
SCRUMLR_ANALYTICS_SRC=''
```

### Clarity id

The clarity id to use [Clarity](https://clarity.microsoft.com/).

```ini
SCRUMLR_CLARITY_ID=''
```

:::note
This variable currently has no effect. The `Clarity.init` call in `src/index.tsx` is commented out, pending an explicit
opt-in mechanism for third-party tracking.
:::

## Backend

### Log Level

The log level for the backend.
Can be one of `DEBUG`, `INFO`, `WARN`, `ERROR`, `FATAL`. Defaults to `INFO` if not set.

```ini
SCRUMLR_LOG_LEVEL='INFO'
```

### Swagger page

The swagger page can be enabled by setting

```ini
SCRUMLR_ENABLE_SWAGGER='true'
```

By deafult the swagger page is disabled.

### Server Port

The port on which the backend should listen for incoming connections.

```ini
SCRUMLR_SERVER_PORT='8080'
```

### Server Address

The IP address on which the backend should listen for incoming connections.
Defaults is an empty string, meaning all available IP addresses.

```ini
SCRUMLR_SERVER_LISTEN_ADDRESS=''
```

### NATS URL

The URL of the NATS server.
You can either use a NATS server or a Redis server for the backend communication.
Only configure one of the two.

```ini
SCRUMLR_SERVER_NATS_URL=''
```

Use a `tls://` URL to enforce TLS. If the NATS server certificate is issued by your own CA, set the path to a PEM
file with that CA. Setting it also enforces TLS. See [Encryption in transit and at rest](/self-hosting/encryption/).

```ini
SCRUMLR_SERVER_NATS_CA_FILE=''
```

**Note**: If a redis and nats address are defined, the redis address takes precedence and will be used.

### Redis Variables

You can either use a NATS server or a Redis server for the backend communication.
Only configure one of the two.

```ini
SCRUMLR_SERVER_REDIS_HOST=''
SCRUMLR_SERVER_REDIS_USERNAME=''
SCRUMLR_SERVER_REDIS_PASSWORD=''
```

To connect to Redis with TLS, set `SCRUMLR_SERVER_REDIS_TLS` to `true`. Optionally, set the path to a PEM file with
the CA certificates to trust instead of the system trust store (only together with `SCRUMLR_SERVER_REDIS_TLS`).
See [Encryption in transit and at rest](/self-hosting/encryption/).

```ini
SCRUMLR_SERVER_REDIS_TLS=''
SCRUMLR_SERVER_REDIS_CA_FILE=''
```

**Note**: If a redis and nats address are defined, the redis address takes precedence and will be used.

### Insecure Mode

Uses the insecure private key for JWT token signing.
**Do not use in production!**

```ini
SCRUMLR_INSECURE=''
```

### Private Key

The private key used to sign the JWT tokens.
Please generate a new key for production use and keep it secure.

```ini
SCRUMLR_PRIVATE_KEY=''
```

### Database

To configure the database you can choose between two options.
The first option is to configure the URL of the PostgreSQL database.
Credentials are passed in the URL.
Use TLS for every database that is not on the same host, e.g. `?sslmode=verify-full&sslrootcert=/path/to/ca.crt`.
`?sslmode=disable` is only meant for local development or a database on the same host.
See [Encryption in transit and at rest](/self-hosting/encryption/).

```ini
SCRUMLR_SERVER_DATABASE_URL='postgres://user:password@host:port/database'
```

The second option is to configure the database with the following three variables

```ini
SCRUMLR_SERVER_DATABASE_HOST=host:port/database
SCRUMLR_SERVER_DATABASE_USER=user
SCRUMLR_SERVER_DATABASE_PASSWORD=password
```

From these variables the database url is created. All three variables must be set that this option to be used.
The same TLS parameters can be appended to the database host. `?sslmode=disable` is only meant for local development
or a database on the same host, see [Encryption in transit and at rest](/self-hosting/encryption/).

**Note:** If both options are configured, the database url takes precedence and will be used.

### Base Path

The base path of the API. The default is `/`.

```ini
SCRUMLR_BASE_PATH=''
```

### Disable Anonymous Login

If set to `true`, users won't be able to log in anonymously, forcing them to use a provider (any OAuth or OIDC).
Note that if this is set to `true`, and no valid providers are available, login won't be possible at all.
Default is `false`.

```ini
SCRUMLR_DISABLE_ANONYMOUS_LOGIN=false
```

### Allow Anonymous Template Creation

If set to `false`, users won't be able to create custom templates anonymously (i.e., not using OAuth).
They can still create boards using recommended templates.
Default is `false`.

```ini
SCRUMLR_ALLOW_ANONYMOUS_CUSTOM_TEMPLATES=false
```

### Allow Anonymous Board Creation

If set to `false`, users won't be able to create boards anonymously (i.e., not using OAuth).
This applies to creating boards from both recommended and custom templates.
They can still join existing boards.
Default is `true`.

```ini
SCRUMLR_ALLOW_ANONYMOUS_BOARD_CREATION=true
```

### Allow Anonymous History

If set to `false`, anonymous users (i.e., not using OAuth) won't be able to view their board history.
Default is `false`.

```ini
SCRUMLR_ALLOW_ANONYMOUS_HISTORY=false
```

### Enable Experimental File System Store

Enables an experimental file store for session cookies, which is used during OAuth authentication to store session info
while on the provider page.
Required for some OIDC providers, since their session cookies exceed the size limit of 4KB.
Default is `false`.

```ini
SCRUMLR_ENABLE_EXPERIMENTAL_AUTH_FILE_SYSTEM_STORE=false
```

### Auth Callback Host

The host to which the OAuth callback should redirect.

```ini
SCRUMLR_AUTH_CALLBACK_HOST=''
```

### Google OAuth

Required Google OAuth credentials.
Only configure if you wish to use Google OAuth.

```ini
SCRUMLR_AUTH_GOOGLE_CLIENT_ID=''
SCRUMLR_AUTH_GOOGLE_CLIENT_SECRET=''
```

### GitHub OAuth

Required GitHub OAuth credentials.
Only configure if you wish to use GitHub OAuth.

```ini
SCRUMLR_AUTH_GITHUB_CLIENT_ID=''
SCRUMLR_AUTH_GITHUB_CLIENT_SECRET=''
```

### Microsoft OAuth

Required Microsoft OAuth credentials.
Only configure if you wish to use Microsoft OAuth.

```ini
SCRUMLR_AUTH_MICROSOFT_CLIENT_ID=''
SCRUMLR_AUTH_MICROSOFT_CLIENT_SECRET=''
```

### Azure AD OAuth

Required Azure AD OAuth credentials.
Only configure if you wish to use Azure AD OAuth.

```ini
SCRUMLR_AUTH_AZURE_AD_TENANT_ID=''
SCRUMLR_AUTH_AZURE_AD_CLIENT_ID=''
SCRUMLR_AUTH_AZURE_AD_CLIENT_SECRET=''
```

### Apple OAuth

Required Apple OAuth credentials.
Only configure if you wish to use Apple OAuth.

```ini
SCRUMLR_AUTH_APPLE_CLIENT_ID=''
SCRUMLR_AUTH_APPLE_CLIENT_SECRET=''
```

### OpenID Connect OAuth

Required OIDC credentials.
Only configure if you wish to use generic OpenID Connect Authentication.

```ini
SCRUMLR_AUTH_OIDC_CLIENT_ID=''
SCRUMLR_AUTH_OIDC_CLIENT_SECRET=''
SCRUMLR_AUTH_OIDC_DISCOVERY_URL=''
SCRUMLR_AUTH_OIDC_USER_IDENT_SCOPE=''
SCRUMLR_AUTH_OIDC_USER_NAME_SCOPE=''
```

Note: Might require larger session store to be active, see [SCRUMLR_ENABLE_EXPERIMENTAL_AUTH_FILE_SYSTEM_STORE](#enable-experimental-file-system-store)

### Session Secret

The secret for the session. This secret is used by gothic.
This needs to be configured if you are using an authentication provider.

```ini
SESSION_SECRET=''
```

### Settings Encryption Key

A base64 encoded 32 byte key that encrypts secrets stored in the database, e.g. the client secrets of login providers
added in the admin UI. Generate one with `openssl rand -base64 32`. Without it (or without
[SCRUMLR_AUTH_CALLBACK_HOST](#auth-callback-host) and [SESSION_SECRET](#session-secret)) login providers cannot be
added in the admin UI.

```ini
SCRUMLR_SETTINGS_ENCRYPTION_KEY=''
```

### Login Providers in Private Networks

Login providers added in the admin UI are only reached at public addresses: the server refuses to connect to
loopback, private, link-local and other internal addresses for them, also when a host name resolves to such an
address. This keeps admins from making the server send requests into its own network. Set this to `true` if the
identity provider runs in a private network, e.g. a Keycloak in the company network. With `true` the proxy settings
of the environment (`HTTPS_PROXY`) apply to these requests as well. Default is `false`.

```ini
SCRUMLR_AUTH_PROVIDERS_ALLOW_PRIVATE_NETWORKS=false
```

### Feedback Webhook URL

A webhook URL to which feedback should be sent.
This is not required.

```ini
SCRUMLR_FEEDBACK_WEBHOOK_URL=''
```

### OpenTelemetry

To configure the backend to send logs, metrics and traces use one of the following variables
If non of the variables is set, no logs, metrics and traces are collected.

```ini
SCRUMLR_OTEL_GRPC=''
SCRUMLR_OTEL_HTTP=''
```

Note: If both variables are set, the grpc endpoint is used.

### Rate limits

The scrumlr backend has two rate limiter built in. One for joining a board and one for the templates.
These can be configured through the following variables

```ini
SCRUMLR_JOIN_RATE_LIMIT=
SCRUMLR_TEMPLATE_RATE_LIMIT=
```

The variable `SCRUMLR_JOIN_RATE_LIMIT` sets the number of join requests per 5 seconds. It defaults to 3 requests.
The variable `SCRUMLR_TEMPLATE_RATE_LIMIT` sets the number of requests for the templates per second. It defaults to 20
requests.

### Content encryption

Opt-in. Encrypts the texts of notes with a key per board that is wrapped by the configured keys. Read
[Encrypting board contents](/self-hosting/content-encryption/) before enabling it: it describes the rollout order,
key storage, rotation and the `scrumlr encryption` commands.

```ini
SCRUMLR_CONTENT_ENCRYPTION='off'
SCRUMLR_CONTENT_ENCRYPTION_KEYS=''
SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE=''
SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY=''
SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED=''
```

- `SCRUMLR_CONTENT_ENCRYPTION`: `off` (default), `decrypt` (reads encrypted contents, writes plaintext) or `on`
  (writes encrypted contents). Change it one step at a time: `off` → `decrypt` → `on` and back the same way.
- `SCRUMLR_CONTENT_ENCRYPTION_KEYS`: comma separated `<version>:<base64 32 byte key>` entries. Use either this or
  `SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE`, a file with the same content.
- `SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY`: version of the key for new boards; required with more than one key.
- `SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED`: fingerprint of the active key, confirming the keys are stored safely;
  required for `on`.

The server refuses to start if the configuration does not match the data, e.g. `off` while encrypted contents exist.

### Scrumlr Config Path

The path to the Scrumlr configuration file.

```ini
SCRUMLR_CONFIG_PATH=''
```

### Scrumlr password encoder

The password encoder to encode the password can be choosen. Currently there are the following encoders available

- `sha512`
- `argon2id`

To set a specific password encoder set the environment variable

```ini
SCRUMLR_PASSWORD_ENCODER=
```

If not set it will default to `argon2id`.
