package contentkeys

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

func TestParseMode_AcceptsKnownModesAndTreatsEmptyAsOff(t *testing.T) {
	tests := []struct {
		name string
		want Mode
	}{
		{"", ModeOff},
		{"off", ModeOff},
		{"decrypt", ModeDecrypt},
		{"on", ModeOn},
	}
	for _, tt := range tests {
		t.Run("mode "+tt.name, func(t *testing.T) {
			got, err := ParseMode(tt.name)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestParseMode_RejectsUnknownModes(t *testing.T) {
	for _, name := range []string{"enabled", "true", "of", "on,decrypt"} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseMode(name)
			assert.ErrorIs(t, err, ErrInvalidMode)
		})
	}
}

func writeKeysFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keys")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoadKeyring_ParsesKeysFromTheEnvironmentValue(t *testing.T) {
	keys := newTestKeys(t, 1, 2)

	ring, err := LoadKeyring(Config{Keys: keys.list, ActiveVersion: "1"})

	require.NoError(t, err)
	require.NotNil(t, ring)
	t.Cleanup(ring.Close)
	assert.Equal(t, []uint32{1, 2}, ring.Versions())
	assert.Equal(t, uint32(1), ring.ActiveVersion(), "the configured active version is used, not the highest")
	fp, err := ring.Fingerprint(2)
	require.NoError(t, err)
	assert.Equal(t, keys.fingerprints[2], fp)
}

func TestLoadKeyring_ReadsAndTrimsTheKeysFile(t *testing.T) {
	keys := newTestKeys(t, 3)
	path := writeKeysFile(t, "\n  "+keys.list+"  \n\n")

	ring, err := LoadKeyring(Config{KeysFile: path})

	require.NoError(t, err)
	require.NotNil(t, ring)
	t.Cleanup(ring.Close)
	assert.Equal(t, uint32(3), ring.ActiveVersion())
	fp, err := ring.Fingerprint(3)
	require.NoError(t, err)
	assert.Equal(t, keys.fingerprints[3], fp)
}

func TestLoadKeyring_RejectsKeysAndKeysFileTogether(t *testing.T) {
	keys := newTestKeys(t, 1)
	path := writeKeysFile(t, keys.list)

	ring, err := LoadKeyring(Config{Keys: keys.list, KeysFile: path})

	assert.ErrorIs(t, err, ErrConflictingKeySources)
	assert.Nil(t, ring)
}

func TestLoadKeyring_WithoutKeysReturnsNoKeyringAndNoError(t *testing.T) {
	ring, err := LoadKeyring(Config{ActiveVersion: "1"})

	assert.NoError(t, err)
	assert.Nil(t, ring)
}

func TestLoadKeyring_FailsForAnUnreadableKeysFile(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		ring, err := LoadKeyring(Config{KeysFile: filepath.Join(t.TempDir(), "does-not-exist")})
		assert.Error(t, err)
		assert.Nil(t, ring)
	})
	t.Run("directory", func(t *testing.T) {
		ring, err := LoadKeyring(Config{KeysFile: t.TempDir()})
		assert.Error(t, err)
		assert.Nil(t, ring)
	})
}

func TestLoadKeyring_FailsForAnEmptyKeysFile(t *testing.T) {
	ring, err := LoadKeyring(Config{KeysFile: writeKeysFile(t, " \n ")})

	assert.ErrorIs(t, err, contentcrypto.ErrNoKeys)
	assert.Nil(t, ring)
}

func TestLoadKeyring_ErrorsNeverContainTheFileContent(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	// two keys without an active version cannot be parsed
	path := writeKeysFile(t, keys.list)

	ring, err := LoadKeyring(Config{KeysFile: path})

	require.Error(t, err)
	assert.Nil(t, ring)
	for _, secret := range keys.secrets() {
		assert.NotContains(t, err.Error(), secret)
	}
}

func TestLoadKeyring_PassesInvalidKeysThrough(t *testing.T) {
	ring, err := LoadKeyring(Config{Keys: "1:not-base64"})

	assert.ErrorIs(t, err, contentcrypto.ErrInvalidKeyring)
	assert.Nil(t, ring)
	assert.NotContains(t, err.Error(), "not-base64")
}
