package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"go.uber.org/zap"
	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/api"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/boardtemplates"
	"scrumlr.io/server/cache"
	"scrumlr.io/server/common"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/dataprotection"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/info"
	"scrumlr.io/server/initialize"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/serviceinitialize"
	"scrumlr.io/server/users"

	"scrumlr.io/server/auth"

	altsrc "github.com/urfave/cli-altsrc/v3"
	"github.com/urfave/cli-altsrc/v3/toml"
	"github.com/urfave/cli/v3"
	"scrumlr.io/server/cmd/admin"
	"scrumlr.io/server/cmd/boards"
	"scrumlr.io/server/cmd/database"
	"scrumlr.io/server/cmd/encryption"
	"scrumlr.io/server/cmd/healthcheck"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
)

// @title			Scrumlr backend
// @version		5.6.1
// @description	This is the scrumlr backend server. Every route that needs a signed-in user answers 401 with code USER_DELETED when the user does not exist anymore.
// @termsOfService	https://scrumlr.io/terms
// @contact.email	info@scrumlr.io
// @license.name	MIT
// @license.url	https://github.com/inovex/scrumlr.io/blob/main/LICENSE
func main() {
	var tomlconfigFile string

	app := &cli.Command{
		Name:      "scrumlr.io",
		Usage:     "Awesome & scalable server for the scrumlr.io web application",
		UsageText: "scrumlr [sub command] [global options]",
		Action:    run,
		Commands: []*cli.Command{
			healthcheck.RegisterHealthCheckCommand(),
			database.RegisterDatabaseCommands(),
			boards.RegisterBoardCommands(),
			admin.Command(),
			encryption.Command(),
		},
		Flags: []cli.Flag{
			&cli.IntFlag{
				Name:    "port",
				Aliases: []string{"p"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_PORT"),
					toml.TOML("port", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the `port` of the server to launch",
				Value: 8080,
			},
			&cli.StringFlag{
				Name: "address",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_LISTEN_ADDRESS"),
					toml.TOML("address", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the `address` on which the server listens",
				Value: "",
			},
			&cli.StringFlag{
				Name:    "nats",
				Aliases: []string{"n"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_NATS_URL"),
					toml.TOML("nats", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the `url` of the nats server",
				Value: "nats://localhost:4222", // nats://nats:4222
			},
			&cli.StringFlag{
				Name: "redis-address",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_REDIS_HOST"),
					toml.TOML("redis-address", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the `address` of the redis server. Example `localhost:6379`. If redis-address is set, it's used over the default nats",
				Value: "",
			},
			&cli.StringFlag{
				Name: "redis-username",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_REDIS_USERNAME"),
					toml.TOML("redis-username", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the redis user (if required)",
				Value: "",
			},
			&cli.StringFlag{
				Name: "redis-password",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_REDIS_PASSWORD"),
					toml.TOML("redis-password", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the redis password (if required)",
				Value: "",
			},
			&cli.BoolFlag{
				Name: "redis-tls",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_REDIS_TLS"),
					toml.TOML("redis-tls", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "connect to redis with TLS (at least TLS 1.2) and verify the server certificate against the host of redis-address",
				Value: false,
			},
			&cli.StringFlag{
				Name: "redis-ca-file",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_REDIS_CA_FILE"),
					toml.TOML("redis-ca-file", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "`path` to a PEM file with the CA certificates to trust for the redis server certificate instead of the " +
					"system trust store (requires redis-tls)",
				Value: "",
			},
			&cli.StringFlag{
				Name: "nats-ca-file",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_NATS_CA_FILE"),
					toml.TOML("nats-ca-file", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "`path` to a PEM file with the CA certificates to trust for the nats server certificate instead of the " +
					"system trust store. Setting it enforces TLS for the nats connection",
				Value: "",
			},
			&cli.BoolFlag{
				Name:    "insecure",
				Aliases: []string{"i"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_INSECURE"),
					toml.TOML("insecure", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "use default and embedded key to sign jwt's",
				Value: false,
			},
			&cli.StringFlag{
				Name: "unsafe-key",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_UNSAFE_PRIVATE_KEY"),
					toml.TOML("unsafe-key", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the private key which should be replaced by the new key, that'll be used to sign the jwt's - needed in ES512 (ecdsa)",
				Value: "",
			},
			&cli.StringFlag{
				Name: "key",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_PRIVATE_KEY"),
					toml.TOML("key", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the private key, used to sign the jwt's - needed in ES512 (ecdsa)",
			},
			&cli.StringFlag{
				Name:    "database",
				Aliases: []string{"d"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_DATABASE_URL"),
					toml.TOML("database", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the complete connection `url` for the database, e.g. `postgresql://YourUserName:YourPassword:@YourHostname:5432/YourDatabaseName?sslmode=disable`",
				Value: "",
			},
			&cli.StringFlag{
				Name: "database-host",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_DATABASE_HOST"),
					toml.TOML("database-host", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the host name of the database with port e.g. `YourHostName:5432/YourDatabaseName?sslmode=disable`. The host name will be combined with the username and password to form the connection url",
				Value: "",
			},
			&cli.StringFlag{
				Name: "database-username",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_DATABASE_USER"),
					toml.TOML("database-username", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the user name for the database connection. The username name will be combined with the host and password to form the connection url",
				Value: "",
			},
			&cli.StringFlag{
				Name: "database-password",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_SERVER_DATABASE_PASSWORD"),
					toml.TOML("database-password", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "the password for the database connection. The password will be combined with the host and username to form the connection url",
				Value: "",
			},
			&cli.StringFlag{
				Name:    "base-path",
				Aliases: []string{"b"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_BASE_PATH"),
					toml.TOML("base-path", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the base `path` of the application (e.g. '/api'); must start with '/'",
				Required: false,
				Value:    "/",
			},
			&cli.BoolFlag{
				Name: "disable-anonymous-login",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_DISABLE_ANONYMOUS_LOGIN"),
					toml.TOML("disable-anonymous-login", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "enables/disables the login of anonymous clients (deprecated: only used as initial value, manage in the admin UI)",
				Required: false,
				Value:    false,
			},
			&cli.BoolFlag{
				Name: "allow-anonymous-custom-templates",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_ALLOW_ANONYMOUS_CUSTOM_TEMPLATES"),
					toml.TOML("allow-anonymous-custom-templates", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "allows custom templates to be used for anonymous clients (deprecated: only used as initial value, manage in the admin UI)",
				Required: false,
				Value:    false,
			},
			&cli.BoolFlag{
				Name: "allow-anonymous-board-creation",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_ALLOW_ANONYMOUS_BOARD_CREATION"),
					toml.TOML("allow-anonymous-board-creation", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "allows anonymous clients to create new boards (deprecated: only used as initial value, manage in the admin UI)",
				Required: false,
				Value:    true,
			},
			&cli.BoolFlag{
				Name: "allow-anonymous-history",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_ALLOW_ANONYMOUS_HISTORY"),
					toml.TOML("allow-anonymous-history", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "allows anonymous clients to view their history (deprecated: only used as initial value, manage in the admin UI)",
				Required: false,
				Value:    false,
			},
			&cli.BoolFlag{
				Name: "auth-enable-experimental-file-system-store",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_ENABLE_EXPERIMENTAL_AUTH_FILE_SYSTEM_STORE"),
					toml.TOML("auth-enable-experimental-file-system-store", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "enables/disables experimental file system store, in order to allow larger session cookie sizes",
				Required: false,
				Value:    false,
			},
			&cli.StringFlag{
				Name:    "auth-callback-host",
				Aliases: []string{"c"},
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_CALLBACK_HOST"),
					toml.TOML("auth-callback-host", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the protocol and host for the auth provider callbacks (e.g. https://scrumlr.io)",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-google-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_GOOGLE_CLIENT_ID"),
					toml.TOML("auth-google-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for Google",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-google-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_GOOGLE_CLIENT_SECRET"),
					toml.TOML("auth-google-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for Google",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-github-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_GITHUB_CLIENT_ID"),
					toml.TOML("auth-github-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for GitHub",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-github-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_GITHUB_CLIENT_SECRET"),
					toml.TOML("auth-github-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for GitHub",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-microsoft-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_MICROSOFT_CLIENT_ID"),
					toml.TOML("auth-microsoft-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for Microsoft",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-microsoft-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_MICROSOFT_CLIENT_SECRET"),
					toml.TOML("auth-microsoft-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for Microsoft",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-azure-ad-tenant-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_AZURE_AD_TENANT_ID"),
					toml.TOML("auth-azure-ad-tenant-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the tenant `id` for Azure AD",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-azure-ad-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_AZURE_AD_CLIENT_ID"),
					toml.TOML("auth-azure-ad-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for Azure AD",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-azure-ad-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_AZURE_AD_CLIENT_SECRET"),
					toml.TOML("auth-azure-ad-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for Azure AD",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-apple-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_APPLE_CLIENT_ID"),
					toml.TOML("auth-apple-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for Apple",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-apple-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_APPLE_CLIENT_SECRET"),
					toml.TOML("auth-apple-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for Apple",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-oidc-client-id",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_OIDC_CLIENT_ID"),
					toml.TOML("auth-oidc-client-id", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `id` for OpenID Connect",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-oidc-client-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_OIDC_CLIENT_SECRET"),
					toml.TOML("auth-oidc-client-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the client `secret` for OpenID Connect",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-oidc-discovery-url",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_OIDC_DISCOVERY_URL"),
					toml.TOML("auth-oidc-discovery-url", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "URL hosting the OIDC discovery document",
				Required: false,
			},
			&cli.StringFlag{
				Name: "auth-oidc-user-ident-scope",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_OIDC_USER_IDENT_SCOPE"),
					toml.TOML("auth-oidc-user-ident-scope", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "JWT claim to request for the user identifier",
				Value: "openid",
			},
			&cli.StringFlag{
				Name: "auth-oidc-user-name-scope",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUTH_OIDC_USER_NAME_SCOPE"),
					toml.TOML("auth-oidc-user-name-scope", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "JWT claim to request for the user name",
				Value: "profile",
			},
			&cli.StringFlag{
				Name: "session-secret",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SESSION_SECRET"),
					toml.TOML("session-secret", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "Session secret for the authentication provider. Must be provided if an authentication provider is used.",
				Required: false,
			},
			&cli.StringFlag{
				Name: "settings-encryption-key",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar(crypto.EncryptionKeyEnv),
					toml.TOML("settings-encryption-key", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "base64 encoded 32 byte `key` that encrypts secrets stored in the database, e.g. the client secrets of " +
					"login providers added in the admin UI (generate one with 'openssl rand -base64 32'). " +
					"Without it (or without auth-callback-host and session-secret) custom login providers are not available",
				Required: false,
			},
			&cli.BoolFlag{
				Name: "auth-providers-allow-private-networks",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar(authproviders.AllowPrivateNetworksEnv),
					toml.TOML("auth-providers-allow-private-networks", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "allows login providers added in the admin UI to be reached at private, loopback or link-local addresses " +
					"(e.g. an identity provider in the company network). Without it the server only connects to public addresses " +
					"for these providers, so admins cannot make it send requests into its own network",
				Required: false,
				Value:    false,
			},
			&cli.StringFlag{
				Name: "password-encoder",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_PASSWORD_ENCODER"),
					toml.TOML("password-encoder", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "Id of the password encoder to encrypt the passwords. Defaults to `argon2id`. Possible values are: `sha512`, `argon2id`",
				Value: "argon2id",
			},
			&cli.StringFlag{
				Name: "otel-grpc",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_OTEL_GRPC"),
					toml.TOML("otel-grpc", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "grpc connection string for an OpenTelemetry collector",
				Required: false,
			},
			&cli.StringFlag{
				Name: "otel-http",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_OTEL_HTTP"),
					toml.TOML("otel-http", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "http connection string for an OpenTelemetry collector",
				Required: false,
			},
			&cli.StringFlag{
				Name: "log-level",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_LOG_LEVEL"),
					toml.TOML("log-level", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Aliases:  []string{"l"},
				Usage:    "Log level for the logger. Can be one of 'DEBUG', 'INFO', 'WARN', 'ERROR', 'FATAL'. Defaults to INFO.",
				Required: false,
				Value:    "INFO",
			},
			&cli.BoolFlag{
				Name: "disable-check-origin",
				Sources: cli.NewValueSourceChain(
					toml.TOML("disable-check-origin", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "disable check origin (strongly suggestion to only use this for development)",
				Value: false,
			},
			&cli.StringFlag{
				Name: "feedback-webhook-url",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_FEEDBACK_WEBHOOK_URL"),
					toml.TOML("feedback-webhook-url", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "the url where feedback will be sent to",
				Required: false,
			},
			&cli.BoolFlag{
				Name: "enable-swagger",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_ENABLE_SWAGGER"),
					toml.TOML("enable-swagger", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "enable the swagger page",
				Value:    false,
				Required: false,
			},
			&cli.IntFlag{
				Name: "audit-retention-days",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_AUDIT_RETENTION_DAYS"),
					toml.TOML("audit-retention-days", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "number of `days` audit log entries are kept, shown to instance admins (entries are not removed automatically yet)",
				Value:    auditlog.DefaultRetentionDays,
				Required: false,
			},
			&cli.IntFlag{
				Name: "backup-retention-days",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_BACKUP_RETENTION_DAYS"),
					toml.TOML("backup-retention-days", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "number of `days` deleted data remains in backups, shown to instance admins with every deletion (unset: a general notice without a period)",
				Required: false,
			},
			&cli.StringFlag{
				Name: "content-encryption",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_CONTENT_ENCRYPTION"),
					toml.TOML("content-encryption", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage: "`mode` of the encryption of board contents: off (plaintext only), decrypt (read encrypted contents, " +
					"write plaintext) or on (write encrypted contents). Change it only step by step: off, decrypt, on and back",
				Value:    string(contentkeys.ModeOff),
				Required: false,
			},
			&cli.StringFlag{
				Name: "content-encryption-keys",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_CONTENT_ENCRYPTION_KEYS"),
					toml.TOML("content-encryption-keys", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "comma separated `keys` (\"<version>:<base64 32 byte key>\") that encrypt the keys of the boards; not together with content-encryption-keys-file",
				Required: false,
			},
			&cli.StringFlag{
				Name: "content-encryption-keys-file",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_CONTENT_ENCRYPTION_KEYS_FILE"),
					toml.TOML("content-encryption-keys-file", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "`file` with the content encryption keys in the format of content-encryption-keys; not together with content-encryption-keys",
				Required: false,
			},
			&cli.StringFlag{
				Name: "content-encryption-active-key",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_CONTENT_ENCRYPTION_ACTIVE_KEY"),
					toml.TOML("content-encryption-active-key", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "`version` of the content encryption key used for new boards; required when more than one key is configured",
				Required: false,
			},
			&cli.StringFlag{
				Name: "content-key-escrow-confirmed",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED"),
					toml.TOML("content-key-escrow-confirmed", altsrc.NewStringPtrSourcer(&tomlconfigFile)),
				),
				Usage:    "`fingerprint` of the active content encryption key, confirming that the keys are stored safely; required for content-encryption on",
				Required: false,
			},
			&cli.IntFlag{
				Name: "join-rate-limit",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_JOIN_RATE_LIMIT"),
				),
				Usage:    "set the rate limit for joining a board. The limit is set for 5 seconds. The default is 3 requests per 5 second.",
				Value:    3,
				Required: false,
			},
			&cli.IntFlag{
				Name: "template-rate-limit",
				Sources: cli.NewValueSourceChain(
					cli.EnvVar("SCRUMLR_TEMPLATE_RATE_LIMIT"),
				),
				Usage:    "set the rate limit for the templates. The limit is set for 1 second. The default is 20 requests per second.",
				Value:    20,
				Required: false,
			},
			&cli.StringFlag{
				Name:        "config",
				Sources:     cli.EnvVars("SCRUMLR_CONFIG_PATH"),
				Usage:       "TOML `filepath` to be loaded ",
				Required:    false,
				Destination: &tomlconfigFile,
			},
		},
	}

	if err := app.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, cli *cli.Command) error {
	logger.SetLogLevel(cli.String("log-level"))
	log := logger.FromContext(ctx)

	otelShutdown, err := otel.SetupOpenTelemetry(ctx, otel.WithGrpcEndpoint(cli.String("otel-grpc")), otel.WithHttpEndpoint(cli.String("otel-http")))
	if err != nil {
		log.Errorf("failed to setup OpenTelemetry: %w", err)
		return err
	}
	defer func() {
		err = errors.Join(err, otelShutdown(ctx))
	}()

	db, err := initialize.InitializeDatabase(ctx, cli)
	if err != nil {
		log.Errorf("failed to initialize database: %w", err)
		return err
	}

	if !cli.Bool("insecure") && cli.String("key") == "" {
		return errors.New("you may not start the application without a private key. Use 'insecure' flag with caution if you want to use default keypair to sign jwt's")
	}

	rt, err := realtime.InitializeRealtime(ctx, cli)
	if err != nil {
		log.Fatalf("failed to connect to message broker: %v", err)
		return err
	}

	c, err := cache.InitializeCache(ctx, cli)
	if err != nil {
		log.Fatalf("failed to connect to cache: %v", err)
		return err
	}

	basePath := "/"
	if cli.IsSet("base-path") {
		basePath = cli.String("base-path")
		if !strings.HasPrefix(basePath, "/") {
			return errors.New("base path must start with '/'")
		}

		if len(basePath) > 1 {
			basePath = strings.TrimSuffix(basePath, "/")
		}
	}

	providersMap, err := configureAuthProvider(ctx, cli, basePath)
	if err != nil {
		log.Fatalf("failed to configure auth provider: %v", err)
		return err
	}

	passwordEncoder, err := encoder.InitializePasswordEncoder(cli.String("password-encoder"))
	if err != nil {
		log.Fatalf("failed to configure password encoder: %v", err)
		return err
	}

	initializer := serviceinitialize.NewServiceInitializer(db, rt, c, passwordEncoder)

	websocket := initializer.InitializeWebSocketService()

	feedbackService := initializer.InitializeFeedbackService(cli.String("feedback-webhook-url"))
	healthService := initializer.InitializeHealthService()

	boardReactionService := initializer.InitializeBoardReactionService()
	reactionService := initializer.InitializeReactionService()

	columnTemplateService := initializer.InitializeColumnTemplateService()
	boardTemplateService := initializer.InitializeBoardTemplateService(columnTemplateService)

	// flags are checked before the content encryption starts, which may store a changed mode
	auditRetentionDays := cli.Int("audit-retention-days")
	if auditRetentionDays < 1 {
		return fmt.Errorf("audit-retention-days must be at least 1, got %d", auditRetentionDays)
	}
	var backupRetentionDays *int
	if cli.IsSet("backup-retention-days") {
		days := cli.Int("backup-retention-days")
		if days < 1 {
			return fmt.Errorf("backup-retention-days must be at least 1, got %d", days)
		}
		backupRetentionDays = &days
	}

	// changes of instance admins are recorded after they were made (best effort)
	auditWriter := initializer.InitializeAuditWriter()
	// checks the content encryption configuration before the server accepts requests; the notes, board and data
	// protection services are initialized after it, so they seal and open note texts with its keys
	keyConfig, err := contentKeyConfig(cli)
	if err != nil {
		return err
	}
	contentKeys, err := initializer.InitializeContentKeyService(ctx, keyConfig, auditWriter)
	if err != nil {
		log.Errorw("unable to start the content encryption", "err", err)
		return fmt.Errorf("unable to start the content encryption: %w", err)
	}
	defer contentKeys.Close()

	votingService := initializer.InitializeVotingService()
	noteService := initializer.InitializeNotesService()
	columnService := initializer.InitializeColumnService(noteService)

	sessionService := initializer.InitializeSessionService(columnService, noteService)
	sessionRequestService := initializer.InitializeSessionRequestService(sessionService)
	userService := initializer.InitializeUserService(sessionService, noteService)

	keyWithNewlines := strings.ReplaceAll(cli.String("key"), "\\n", "\n")
	unsafeKeyWithNewlines := strings.ReplaceAll(cli.String("unsafe-key"), "\\n", "\n")
	authConfig, err := auth.NewAuthConfiguration(providersMap, unsafeKeyWithNewlines, keyWithNewlines, db, userService)
	if err != nil {
		return fmt.Errorf("unable to setup authentication: %w", err)
	}

	// login providers: the deployment providers and the custom OIDC providers stored in the database
	settingsCipher, customProvidersRedirectURIBase := customLoginProviderSetup(ctx, cli, basePath)
	providerEgress := authproviders.EgressPolicy{AllowPrivateNetworks: cli.Bool("auth-providers-allow-private-networks")}
	loginProviders := initializer.InitializeLoginProviderRegistry(authConfig, settingsCipher, customProvidersRedirectURIBase, providerEgress)
	if err := loginProviders.Reconcile(ctx); err != nil {
		log.Warnw("unable to load the login providers, they are loaded again in the background", "err", err)
	}

	settingsService := initializer.InitializeInstanceSettingsService(loginProviders)
	if err := seedInstanceSettings(ctx, cli, settingsService); err != nil {
		return err
	}
	instanceTemplateService := initializer.InitializeInstanceTemplateService()

	boardService := initializer.InitializeBoardService(sessionService, sessionRequestService, columnService, noteService, reactionService, votingService, userService, settingsService)

	eventFilter := initializer.InitializeEventFilter(boardService, columnService, sessionService)
	// one existence check for the api and the revocations, so a revocation clears the cache used by the api
	userExistence := initializer.InitializeUserExistenceChecker(userService)
	eventListener, revocationSubscriber := initializer.InitializeEventListenerWithRevocation(websocket, eventFilter, sessionService, noteService, userExistence)
	if err := revocationSubscriber.Start(ctx); err != nil {
		log.Errorw("unable to subscribe to session revocations", "err", err)
		return fmt.Errorf("unable to subscribe to session revocations: %w", err)
	}

	infoService := initializer.InitializeInfoService(authConfig, feedbackService, settingsService, info.WithLoginProviders(loginProviders))
	loginProviderService := initializer.InitializeLoginProviderService(loginProviders, settingsCipher, customProvidersRedirectURIBase, settingsService, userService, providerEgress)

	apiInitializer := serviceinitialize.NewApiInitializer(basePath)
	healthApi := apiInitializer.InitializeHealthApi(healthService)
	feedbackApi := apiInitializer.InitializeFeedbackApi(feedbackService)
	infoApi := apiInitializer.InitializeInfoApi(infoService)
	sessionApi := apiInitializer.InitializeSessionApi(sessionService)
	userApi := apiInitializer.InitializeUserApi(userService, sessionService)
	boardTemplateApi := apiInitializer.InitializeBoardTemplateApi(boardTemplateService)
	columnTemplateApi := apiInitializer.InitializeColumnTemplateApi(columnTemplateService)

	routesInitializer := serviceinitialize.NewRoutesInitializer()
	infoRoutes := routesInitializer.InitializeInfoRoutes(infoApi)
	healthRoutes := routesInitializer.InitializeHealthRoutes(healthApi)
	feedbackRoutes := routesInitializer.InitializeFeedbackRoutes(feedbackApi)
	userRoutes := routesInitializer.InitializeUserRoutes(userApi, sessionApi)
	sessionRoutes := routesInitializer.InitializeSessionRoutes(sessionApi)
	swaggerRoutes := routesInitializer.InitializeSwaggerRoutes(basePath)
	boardTemplateRoutes := routesInitializer.InitializeBoardTemplateRoutes(boardTemplateApi)
	columnTemplateRoutes := routesInitializer.InitializeColumnTemplateRoutes(columnTemplateApi)
	recommendedTemplateRoutes := boardtemplates.NewRecommendedTemplatesRouter(instanceTemplateService)

	adminAuditLogRoutes := auditlog.NewRouter(auditlog.NewAPI(initializer.InitializeAuditLogService(auditRetentionDays)))
	adminSettingsRoutes := instancesettings.NewRouter(instancesettings.NewAPI(settingsService, instancesettings.WithAuditWriter(auditWriter)))
	adminTemplateRoutes := boardtemplates.NewAdminTemplatesRouter(instanceTemplateService, boardtemplates.WithAuditWriter(auditWriter))
	adminProviderRoutes := authproviders.NewRouter(authproviders.NewAPI(loginProviderService, authproviders.WithAuditWriter(auditWriter)))
	instanceAdminService := initializer.InitializeInstanceAdminService()
	adminAdminsRoutes := users.NewAdminsRouter(instanceAdminService, users.WithAuditWriter(auditWriter))
	adminLookupAPI := adminlookup.NewAPI(initializer.InitializeAdminLookupService(auditWriter))
	dataProtectionAPI := dataprotection.NewAPI(initializer.InitializeDataProtectionService(auditWriter, boardService, noteService, sessionService, backupRetentionDays))

	s := api.New(
		basePath,
		rt,
		authConfig,

		healthRoutes,
		feedbackRoutes,
		infoRoutes,
		userRoutes,
		sessionRoutes,
		swaggerRoutes,
		boardTemplateRoutes,
		columnTemplateRoutes,
		recommendedTemplateRoutes,
		adminSettingsRoutes,
		adminTemplateRoutes,

		boardService,
		columnService,
		votingService,
		userService,
		noteService,
		reactionService,
		sessionService,
		sessionRequestService,
		boardReactionService,
		eventListener,

		settingsService,

		logger.GetLogLevel() == zap.DebugLevel,
		!cli.Bool("disable-check-origin"),
		cli.Bool("auth-enable-experimental-file-system-store"),
		cli.Bool("enable-swagger"),
		cli.Int("join-rate-limit"),
		cli.Int("template-rate-limit"),

		api.WithLoginProviders(loginProviders),
		api.WithAdminProviderRoutes(adminProviderRoutes),
		api.WithAdminAdminsRoutes(adminAdminsRoutes),
		api.WithAdminUsersRegistrar(adminLookupAPI.RegisterUserRoutes),
		api.WithAdminBoardsRegistrar(adminLookupAPI.RegisterBoardRoutes),
		api.WithAdminUsersRegistrar(dataProtectionAPI.RegisterUserRoutes),
		api.WithAdminBoardsRegistrar(dataProtectionAPI.RegisterBoardRoutes),
		api.WithAdminAuditLogRoutes(adminAuditLogRoutes),
		api.WithAuditWriter(auditWriter),
		api.WithUserExistenceChecker(userExistence),
	)

	// other replicas change login providers too: deleted or disabled providers stop working here within this interval
	go loginProviders.Run(ctx, loginProviderReconcileInterval)

	listen := fmt.Sprintf("%s:%d", cli.String("address"), cli.Int("port"))
	logger.Get().Infow("starting server", "base-path", basePath, "listen", listen)
	return http.ListenAndServe(listen, s)
}

// contentKeyConfig reads the content encryption flags.
func contentKeyConfig(cli *cli.Command) (contentkeys.Config, error) {
	mode, err := contentkeys.ParseMode(cli.String("content-encryption"))
	if err != nil {
		return contentkeys.Config{}, err
	}
	return contentkeys.Config{
		Mode:            mode,
		Keys:            cli.String("content-encryption-keys"),
		KeysFile:        cli.String("content-encryption-keys-file"),
		ActiveVersion:   cli.String("content-encryption-active-key"),
		EscrowConfirmed: cli.String("content-key-escrow-confirmed"),
		Release:         release(),
	}, nil
}

// release is the version of the running build as reported by the Go toolchain.
func release() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "unknown"
	}
	return info.Main.Version
}

// seedInstanceSettings stores the deprecated anonymous flags as initial instance settings and warns about explicitly
// set flags that are ignored because the stored setting differs.
func seedInstanceSettings(ctx context.Context, cli *cli.Command, seeder serviceinitialize.InstanceSettingsSeeder) error {
	log := logger.FromContext(ctx)

	flags := instancesettings.LegacyFlags{
		DisableAnonymousLogin:         cli.Bool("disable-anonymous-login"),
		AllowAnonymousBoardCreation:   cli.Bool("allow-anonymous-board-creation"),
		AllowAnonymousCustomTemplates: cli.Bool("allow-anonymous-custom-templates"),
		AllowAnonymousHistory:         cli.Bool("allow-anonymous-history"),
	}

	diverging, err := serviceinitialize.SeedInstanceSettings(ctx, seeder, flags, cli.IsSet)
	if err != nil {
		return err
	}

	for _, key := range diverging {
		for flagName, flagKey := range instancesettings.LegacyFlagKeys {
			if flagKey == key {
				log.Warnw("deprecated flag is ignored because the instance setting was changed, manage it in the admin UI", "flag", flagName, "setting", key)
			}
		}
	}
	return nil
}

// loginProviderReconcileInterval is the time after which changes of login providers on other replicas take effect.
const loginProviderReconcileInterval = 5 * time.Second

// customLoginProviderSetup returns the cipher for the client secrets and the start of the callback url of custom
// login providers. Both are empty if custom providers are not available: without encryption key, auth callback host
// or session secret. The server starts anyway.
func customLoginProviderSetup(ctx context.Context, cli *cli.Command, basePath string) (*crypto.Cipher, string) {
	log := logger.FromContext(ctx)

	cipher, cipherErr := serviceinitialize.NewSettingsCipher(cli.String("settings-encryption-key"))
	redirectURIBase := loginRedirectURIBase(cli.String("auth-callback-host"), basePath)
	reasons := customLoginProviderUnavailability(cipher, cipherErr, redirectURIBase, cli.String("session-secret") != "")
	if len(reasons) == 0 {
		return cipher, redirectURIBase
	}

	// the key itself is never logged, only why it cannot be used
	log.Warnw("custom login providers are not available, the server starts without them", "reasons", reasons)
	return nil, ""
}

// customLoginProviderUnavailability lists why custom login providers are not available, empty if they are.
func customLoginProviderUnavailability(cipher *crypto.Cipher, cipherErr error, redirectURIBase string, hasSessionSecret bool) []string {
	var reasons []string
	switch {
	case cipherErr != nil:
		reasons = append(reasons, fmt.Sprintf("the settings encryption key (%s) is invalid: %v", crypto.EncryptionKeyEnv, cipherErr))
	case cipher == nil:
		reasons = append(reasons, fmt.Sprintf("no settings encryption key (%s) is configured", crypto.EncryptionKeyEnv))
	}
	if redirectURIBase == "" {
		reasons = append(reasons, "no auth callback host (SCRUMLR_AUTH_CALLBACK_HOST) is configured")
	}
	if !hasSessionSecret {
		reasons = append(reasons, "no session secret (SESSION_SECRET) is configured")
	}
	return reasons
}

// loginRedirectURIBase is the start of the callback url of the login providers, followed by "<provider>/callback".
func loginRedirectURIBase(callbackHost, basePath string) string {
	if callbackHost == "" {
		return ""
	}
	return fmt.Sprintf("%s%s/login/", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/"))
}

func configureAuthProvider(ctx context.Context, cli *cli.Command, basePath string) (map[string]auth.AuthProviderConfiguration, error) {
	log := logger.FromContext(ctx)
	providersMap := make(map[string]auth.AuthProviderConfiguration)

	log.Debug("configuring auth provider")

	callbackHost := cli.String("auth-callback-host")
	if callbackHost == "" {
		log.Info("No auth callback host configured. Can not configure any auth provider")
		return providersMap, nil
	}

	if cli.String("auth-google-client-id") != "" && cli.String("auth-google-client-secret") != "" {
		log.Info("Using google authentication")
		providersMap[(string)(common.Google)] = auth.AuthProviderConfiguration{
			ClientId:     cli.String("auth-google-client-id"),
			ClientSecret: cli.String("auth-google-client-secret"),
			RedirectUri:  fmt.Sprintf("%s%s/login/google/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
		}
	}

	if cli.String("auth-github-client-id") != "" && cli.String("auth-github-client-secret") != "" {
		log.Info("Using github authentication")
		providersMap[(string)(common.GitHub)] = auth.AuthProviderConfiguration{
			ClientId:     cli.String("auth-github-client-id"),
			ClientSecret: cli.String("auth-github-client-secret"),
			RedirectUri:  fmt.Sprintf("%s%s/login/github/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
		}
	}

	if cli.String("auth-microsoft-client-id") != "" && cli.String("auth-microsoft-client-secret") != "" {
		log.Info("Using microsoft authentication")
		providersMap[(string)(common.Microsoft)] = auth.AuthProviderConfiguration{
			ClientId:     cli.String("auth-microsoft-client-id"),
			ClientSecret: cli.String("auth-microsoft-client-secret"),
			RedirectUri:  fmt.Sprintf("%s%s/login/microsoft/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
		}
	}

	if cli.String("auth-azure-ad-tenant-id") != "" && cli.String("auth-azure-ad-client-id") != "" && cli.String("auth-azure-ad-client-secret") != "" {
		log.Info("Using azure authentication")
		providersMap[(string)(common.AzureAd)] = auth.AuthProviderConfiguration{
			TenantId:     cli.String("auth-azure-ad-tenant-id"),
			ClientId:     cli.String("auth-azure-ad-client-id"),
			ClientSecret: cli.String("auth-azure-ad-client-secret"),
			RedirectUri:  fmt.Sprintf("%s%s/login/azure_ad/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
		}
	}

	if cli.String("auth-apple-client-id") != "" && cli.String("auth-apple-client-secret") != "" {
		log.Info("Using apple authentication.")
		providersMap[(string)(common.Apple)] = auth.AuthProviderConfiguration{
			ClientId:     cli.String("auth-apple-client-id"),
			ClientSecret: cli.String("auth-apple-client-secret"),
			RedirectUri:  fmt.Sprintf("%s%s/login/apple/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
		}
	}

	if cli.String("auth-oidc-discovery-url") != "" && cli.String("auth-oidc-client-id") != "" && cli.String("auth-oidc-client-secret") != "" {
		log.Info("Using oidc authentication.")
		providersMap[(string)(common.TypeOIDC)] = auth.AuthProviderConfiguration{
			ClientId:       cli.String("auth-oidc-client-id"),
			ClientSecret:   cli.String("auth-oidc-client-secret"),
			RedirectUri:    fmt.Sprintf("%s%s/login/oidc/callback", strings.TrimSuffix(callbackHost, "/"), strings.TrimSuffix(basePath, "/")),
			DiscoveryUri:   cli.String("auth-oidc-discovery-url"),
			UserIdentScope: cli.String("auth-oidc-user-ident-scope"),
			UserNameScope:  cli.String("auth-oidc-user-name-scope"),
		}
	}

	// session secret is used by the auth lib github.com/markbates/goth
	// the lib takes the session secret from the env var
	if cli.String("session-secret") == "" && len(providersMap) != 0 {
		return nil, errors.New("you may not start the application without a session secret if an authentication provider is configured")
	}

	log.Debugf("Configured %d auth provider", len(providersMap))

	return providersMap, nil
}
