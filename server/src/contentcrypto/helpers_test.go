package contentcrypto_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

// patternKey returns 32 distinct, deterministic key bytes for the given seed.
func patternKey(seed byte) []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)*7 + seed*31 + 1
	}
	return key
}

func randomKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	_, err := rand.Read(key)
	require.NoError(t, err)
	return key
}

func b64(key []byte) string {
	return base64.StdEncoding.EncodeToString(key)
}

func entry(version uint32, key []byte) string {
	return fmt.Sprintf("%d:%s", version, b64(key))
}

func entries(list ...string) string {
	return strings.Join(list, ",")
}

func mustKeyring(t *testing.T, keys, active string) *contentcrypto.Keyring {
	t.Helper()
	k, err := contentcrypto.ParseKeyring(keys, active)
	require.NoError(t, err)
	t.Cleanup(k.Close)
	return k
}

// substrings returns every substring of s with at least minLen characters, ignoring base64 padding.
func substrings(s string, minLen int) []string {
	s = strings.TrimRight(s, "=")
	var out []string
	for i := 0; i+minLen <= len(s); i++ {
		out = append(out, s[i:i+minLen])
	}
	return out
}
