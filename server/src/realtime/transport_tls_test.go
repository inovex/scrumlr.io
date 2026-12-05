package realtime

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// writeTestCA writes a freshly generated self-signed CA certificate as PEM into a temporary file.
func writeTestCA(t *testing.T) (string, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "scrumlr test ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	return path, cert
}

func writeTestFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestRedisTLSConfig_IsNilWhenTLSIsNotEnabled(t *testing.T) {
	config, err := redisTLSConfig(RedisServer{Addr: "redis.example.com:6379"})

	assert.NoError(t, err)
	assert.Nil(t, config)
}

func TestRedisTLSConfig_RequiresTLS12AndVerifiesTheHostOfTheAddress(t *testing.T) {
	tests := []struct {
		addr       string
		serverName string
	}{
		{addr: "redis.example.com:6380", serverName: "redis.example.com"},
		{addr: "redis.example.com", serverName: "redis.example.com"},
		{addr: "10.0.0.7:6379", serverName: "10.0.0.7"},
		{addr: "[::1]:6379", serverName: "::1"},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			config, err := redisTLSConfig(RedisServer{Addr: tt.addr, TLS: true})

			require.NoError(t, err)
			require.NotNil(t, config)
			assert.Equal(t, uint16(tls.VersionTLS12), config.MinVersion)
			assert.Equal(t, tt.serverName, config.ServerName)
			assert.False(t, config.InsecureSkipVerify)
			assert.Nil(t, config.RootCAs, "without a CA file the system trust store is used")
		})
	}
}

func TestRedisTLSConfig_TrustsTheConfiguredCA(t *testing.T) {
	caFile, ca := writeTestCA(t)

	config, err := redisTLSConfig(RedisServer{Addr: "redis:6379", TLS: true, CAFile: caFile})

	require.NoError(t, err)
	require.NotNil(t, config)
	require.NotNil(t, config.RootCAs)
	_, err = ca.Verify(x509.VerifyOptions{Roots: config.RootCAs})
	assert.NoError(t, err, "certificates issued by the configured CA must be trusted")
}

func TestRedisTLSConfig_FailsForUnusableCAFile(t *testing.T) {
	tests := []struct {
		name   string
		caFile string
	}{
		{name: "missing file", caFile: filepath.Join(t.TempDir(), "missing.pem")},
		{name: "no certificate in file", caFile: writeTestFile(t, "not a certificate")},
		{name: "empty file", caFile: writeTestFile(t, "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := redisTLSConfig(RedisServer{Addr: "redis:6379", TLS: true, CAFile: tt.caFile})

			require.Error(t, err)
			assert.Nil(t, config)
			assert.Contains(t, err.Error(), "redis-ca-file")
			assert.Contains(t, err.Error(), tt.caFile)
		})
	}
}

func TestRedisTLSConfig_FailsForCAFileWithoutTLS(t *testing.T) {
	caFile, _ := writeTestCA(t)

	config, err := redisTLSConfig(RedisServer{Addr: "redis:6379", CAFile: caFile})

	require.Error(t, err)
	assert.Nil(t, config)
	assert.Contains(t, err.Error(), "redis-tls")
}

func TestNewRedis_WithTLSConfiguresTheClientForTLS(t *testing.T) {
	caFile, _ := writeTestCA(t)

	broker, err := NewRedis(RedisServer{Addr: "redis.example.com:6380", TLS: true, CAFile: caFile})

	require.NoError(t, err)
	tlsConfig := broker.Con.(*redisClient).con.Options().TLSConfig
	require.NotNil(t, tlsConfig)
	assert.Equal(t, "redis.example.com", tlsConfig.ServerName)
	assert.NotNil(t, tlsConfig.RootCAs)
}

func TestNewRedis_WithoutTLSKeepsAPlainConnection(t *testing.T) {
	broker, err := NewRedis(RedisServer{Addr: "redis.example.com:6379"})

	require.NoError(t, err)
	assert.Nil(t, broker.Con.(*redisClient).con.Options().TLSConfig)
}

func TestNewRedis_FailsForInvalidCAFile(t *testing.T) {
	_, err := NewRedis(RedisServer{Addr: "redis:6379", TLS: true, CAFile: writeTestFile(t, "garbage")})

	assert.Error(t, err)
}

func applyNatsOptions(t *testing.T, options []nats.Option) (*nats.Options, error) {
	t.Helper()
	natsOptions := nats.GetDefaultOptions()
	for _, option := range options {
		if err := option(&natsOptions); err != nil {
			return nil, err
		}
	}
	return &natsOptions, nil
}

func TestNatsTLSOptions_AreEmptyWithoutCAFile(t *testing.T) {
	options, err := applyNatsOptions(t, natsTLSOptions(""))

	require.NoError(t, err)
	assert.False(t, options.Secure)
	assert.Nil(t, options.RootCAsCB)
}

func TestNatsTLSOptions_TrustTheConfiguredCAAndRequireTLS(t *testing.T) {
	caFile, ca := writeTestCA(t)

	options, err := applyNatsOptions(t, natsTLSOptions(caFile))

	require.NoError(t, err)
	assert.True(t, options.Secure, "a configured CA enforces TLS")
	require.NotNil(t, options.RootCAsCB)
	pool, err := options.RootCAsCB()
	require.NoError(t, err)
	_, err = ca.Verify(x509.VerifyOptions{Roots: pool})
	assert.NoError(t, err, "certificates issued by the configured CA must be trusted")
}

func TestNatsTLSOptions_FailForUnusableCAFile(t *testing.T) {
	_, err := applyNatsOptions(t, natsTLSOptions(writeTestFile(t, "not a certificate")))

	assert.Error(t, err)
}

func TestNewNats_FailsForInvalidCAFileBeforeConnecting(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.pem")

	broker, err := NewNats("nats://127.0.0.1:1", natsTLSOptions(missing)...)

	require.Error(t, err)
	assert.Nil(t, broker)
	assert.Contains(t, err.Error(), "rootCA")
}

func transportFlags() *cli.Command {
	return &cli.Command{
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "redis-address"},
			&cli.StringFlag{Name: "redis-username"},
			&cli.StringFlag{Name: "redis-password"},
			&cli.BoolFlag{Name: "redis-tls"},
			&cli.StringFlag{Name: "redis-ca-file"},
			&cli.StringFlag{Name: "nats"},
			&cli.StringFlag{Name: "nats-ca-file"},
		},
	}
}

func TestInitializeRealtime_RedisTLSFailsForInvalidCAFile(t *testing.T) {
	init := transportFlags()
	require.NoError(t, init.Set("redis-address", "redis:6379"))
	require.NoError(t, init.Set("redis-tls", "true"))
	require.NoError(t, init.Set("redis-ca-file", writeTestFile(t, "not a certificate")))

	_, err := InitializeRealtime(t.Context(), init)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis-ca-file")
}

func TestInitializeRealtime_RedisTLSIsPassedToTheClient(t *testing.T) {
	caFile, _ := writeTestCA(t)
	init := transportFlags()
	require.NoError(t, init.Set("redis-address", "redis.example.com:6380"))
	require.NoError(t, init.Set("redis-tls", "true"))
	require.NoError(t, init.Set("redis-ca-file", caFile))

	broker, err := InitializeRealtime(t.Context(), init)

	require.NoError(t, err)
	tlsConfig := broker.Con.(*redisClient).con.Options().TLSConfig
	require.NotNil(t, tlsConfig)
	assert.Equal(t, "redis.example.com", tlsConfig.ServerName)
	assert.NotNil(t, tlsConfig.RootCAs)
}

func TestInitializeRealtime_NatsCAFileFailsForInvalidFile(t *testing.T) {
	init := transportFlags()
	require.NoError(t, init.Set("nats", "nats://127.0.0.1:1"))
	require.NoError(t, init.Set("nats-ca-file", writeTestFile(t, "not a certificate")))

	_, err := InitializeRealtime(t.Context(), init)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "root certificate")
}

func TestIgnoredTransportTLSWarnings(t *testing.T) {
	tests := []struct {
		name         string
		redisAddress string
		redisTLS     bool
		redisCAFile  string
		natsCAFile   string
		want         []string
	}{
		{name: "no tls options with nats", want: nil},
		{name: "no tls options with redis", redisAddress: "redis:6379", want: nil},
		{name: "nats ca file with nats", natsCAFile: "/ca.pem", want: nil},
		{name: "redis tls with redis", redisAddress: "redis:6379", redisTLS: true, redisCAFile: "/ca.pem", want: nil},
		{name: "nats ca file with redis", redisAddress: "redis:6379", natsCAFile: "/ca.pem", want: []string{"nats-ca-file"}},
		{name: "redis tls with nats", redisTLS: true, want: []string{"redis-tls"}},
		{name: "redis ca file with nats", redisCAFile: "/ca.pem", want: []string{"redis-ca-file"}},
		{name: "all redis options with nats", redisTLS: true, redisCAFile: "/ca.pem", want: []string{"redis-tls", "redis-ca-file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ignoredTransportTLSOptions(tt.redisAddress, tt.redisTLS, tt.redisCAFile, tt.natsCAFile))
		})
	}
}
