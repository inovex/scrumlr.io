package contentcrypto_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

var (
	key1 = patternKey(1)
	key2 = patternKey(2)
	key3 = patternKey(3)
)

func TestParseKeyring_AcceptsValidKeyLists(t *testing.T) {
	tests := []struct {
		name           string
		keys           string
		active         string
		wantActive     uint32
		wantVersions   []uint32
		wantNotPresent []uint32
	}{
		{
			name:         "a single key without an active version is active",
			keys:         entry(1, key1),
			active:       "",
			wantActive:   1,
			wantVersions: []uint32{1},
		},
		{
			name:         "a single key with its version as active",
			keys:         entry(7, key1),
			active:       "7",
			wantActive:   7,
			wantVersions: []uint32{7},
		},
		{
			name:           "whitespace and line breaks around entries are allowed",
			keys:           "  " + entry(1, key1) + " ,\n\t" + entry(2, key2) + "\n",
			active:         "2",
			wantActive:     2,
			wantVersions:   []uint32{1, 2},
			wantNotPresent: []uint32{0, 3},
		},
		{
			name:         "versions are reported in ascending order regardless of input order",
			keys:         entries(entry(30, key3), entry(1, key1), entry(4, key2)),
			active:       "4",
			wantActive:   4,
			wantVersions: []uint32{1, 4, 30},
		},
		{
			name:         "an older version can stay active although a newer one exists",
			keys:         entries(entry(1, key1), entry(2, key2)),
			active:       "1",
			wantActive:   1,
			wantVersions: []uint32{1, 2},
		},
		{
			name:         "the largest uint32 is a valid version",
			keys:         entry(4294967295, key1),
			active:       "4294967295",
			wantActive:   4294967295,
			wantVersions: []uint32{4294967295},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k := mustKeyring(t, tt.keys, tt.active)

			assert.Equal(t, tt.wantActive, k.ActiveVersion())
			assert.Equal(t, tt.wantVersions, k.Versions())
			for _, v := range tt.wantVersions {
				assert.True(t, k.Has(v), "version %d must be present", v)
			}
			for _, v := range tt.wantNotPresent {
				assert.False(t, k.Has(v), "version %d must not be present", v)
			}
		})
	}
}

func TestParseKeyring_RejectsInvalidKeyLists(t *testing.T) {
	short := b64(key1[:31])
	long := b64(append(append([]byte{}, key1...), 0x42))

	tests := []struct {
		name    string
		keys    string
		active  string
		wantErr error
	}{
		{name: "empty list", keys: "", wantErr: contentcrypto.ErrNoKeys},
		{name: "only whitespace", keys: " \n\t ", wantErr: contentcrypto.ErrNoKeys},
		{name: "entry without version separator", keys: "abc", wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "key without version", keys: b64(key1), wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "version without key", keys: "1:", wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "non numeric version", keys: "abc:" + b64(key1), wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "version zero", keys: entry(0, key1), wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "negative version", keys: "-1:" + b64(key1), wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "version larger than uint32", keys: "4294967296:" + b64(key1), wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "key that is not base64", keys: "1:not*base64!", wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "key with 31 bytes", keys: "1:" + short, wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "key with 33 bytes", keys: "1:" + long, wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "duplicate version", keys: entries(entry(1, key1), entry(1, key2)), active: "1", wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "line break inside the key", keys: "1:" + b64(key1)[:20] + "\n" + b64(key1)[20:], wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "carriage return and line feed inside the key", keys: "1:" + b64(key1)[:20] + "\r\n" + b64(key1)[20:], wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "space inside the key", keys: "1:" + b64(key1)[:20] + " " + b64(key1)[20:], wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "invalid entry next to a valid one", keys: entries(entry(1, key1), "2:"+short), active: "1", wantErr: contentcrypto.ErrInvalidKeyring},
		{name: "several keys without active version", keys: entries(entry(1, key1), entry(2, key2)), active: "", wantErr: contentcrypto.ErrActiveKeyMissing},
		{name: "active version that is not in the list", keys: entries(entry(1, key1), entry(2, key2)), active: "3", wantErr: contentcrypto.ErrActiveKeyMissing},
		{name: "active version that is not in a single key list", keys: entry(1, key1), active: "2", wantErr: contentcrypto.ErrActiveKeyMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k, err := contentcrypto.ParseKeyring(tt.keys, tt.active)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Nil(t, k)
		})
	}
}

func TestParseKeyring_RejectsAnActiveVersionThatIsNoNumber(t *testing.T) {
	k, err := contentcrypto.ParseKeyring(entries(entry(1, key1), entry(2, key2)), "abc")

	require.Error(t, err)
	assert.True(t, errorsIsAny(err, contentcrypto.ErrActiveKeyMissing, contentcrypto.ErrInvalidKeyring), "unexpected error: %v", err)
	assert.Nil(t, k)
}

func TestParseKeyring_ErrorsNeverContainKeyMaterial(t *testing.T) {
	short := key3[:31]
	tests := []struct {
		name   string
		keys   string
		active string
	}{
		{name: "duplicate version", keys: entries(entry(1, key1), entry(1, key2)), active: "1"},
		{name: "key with wrong length", keys: entries(entry(1, key1), entry(2, short)), active: "1"},
		{name: "several keys without active version", keys: entries(entry(1, key1), entry(2, key2))},
		{name: "unknown active version", keys: entries(entry(1, key1), entry(2, key2)), active: "9"},
		{name: "version zero", keys: entries(entry(0, key1), entry(2, key2)), active: "2"},
		{name: "non numeric version", keys: entries("x:"+b64(key1), entry(2, key2)), active: "2"},
		{name: "missing comma between entries", keys: entry(1, key1) + " " + entry(2, key2), active: "1"},
		{name: "corrupted base64", keys: entries(entry(1, key1), "2:"+b64(key2)[:20]+"*"+b64(key2)[21:]), active: "1"},
	}
	secrets := [][]byte{key1, key2, short}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := contentcrypto.ParseKeyring(tt.keys, tt.active)
			require.Error(t, err)

			msg := err.Error()
			for _, secret := range secrets {
				for _, part := range substrings(b64(secret), 8) {
					assert.NotContains(t, msg, part, "error message must not contain base64 key material")
				}
				assert.NotContains(t, msg, hex.EncodeToString(secret)[:16], "error message must not contain hex key material")
			}
		})
	}
}

func TestKeyring_FingerprintIsTheTruncatedHMACOfTheFixedLabel(t *testing.T) {
	k := mustKeyring(t, entries(entry(1, key1), entry(2, key2)), "2")

	for v, key := range map[uint32][]byte{1: key1, 2: key2} {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("scrumlr content key fingerprint v1"))
		want := hex.EncodeToString(mac.Sum(nil)[:16])

		got, err := k.Fingerprint(v)

		require.NoError(t, err)
		assert.Equal(t, want, got, "fingerprint of version %d", v)
	}
}

func TestKeyring_FingerprintIsStableHexAndDistinctPerKey(t *testing.T) {
	keys := entries(entry(1, key1), entry(2, key2), entry(3, key3))
	k := mustKeyring(t, keys, "3")
	again := mustKeyring(t, keys, "1")
	hex32 := regexp.MustCompile(`^[0-9a-f]{32}$`)

	seen := map[string]uint32{}
	for v, key := range map[uint32][]byte{1: key1, 2: key2, 3: key3} {
		fp, err := k.Fingerprint(v)
		require.NoError(t, err)
		fpAgain, err := again.Fingerprint(v)
		require.NoError(t, err)

		assert.Regexp(t, hex32, fp)
		assert.Equal(t, fp, fpAgain, "fingerprint must not depend on parse or active version")
		assert.NotContains(t, hex.EncodeToString(key), fp)
		assert.NotContains(t, fp, hex.EncodeToString(key)[:16])
		rawHash := sha256.Sum256(key)
		assert.NotEqual(t, hex.EncodeToString(rawHash[:16]), fp, "fingerprint must not be a plain hash of the key")
		if other, dup := seen[fp]; dup {
			t.Errorf("versions %d and %d share the fingerprint %s", other, v, fp)
		}
		seen[fp] = v
	}
}

func TestKeyring_FingerprintDependsOnKeyNotVersion(t *testing.T) {
	a := mustKeyring(t, entry(1, key1), "")
	b := mustKeyring(t, entry(5, key1), "")

	fpA, err := a.Fingerprint(1)
	require.NoError(t, err)
	fpB, err := b.Fingerprint(5)
	require.NoError(t, err)

	assert.Equal(t, fpA, fpB)
}

func TestKeyring_FingerprintOfUnknownVersionFails(t *testing.T) {
	k := mustKeyring(t, entry(1, key1), "")

	fp, err := k.Fingerprint(2)

	assert.Error(t, err)
	assert.Empty(t, fp)
}

func TestKeyring_FormattingNeverRevealsKeys(t *testing.T) {
	a, b := randomKey(t), randomKey(t)
	k := mustKeyring(t, entries(entry(1, a), entry(2, b)), "2")

	out := fmt.Sprintf("%v %+v %#v %s", k, k, k, k) + k.String() + k.GoString()

	for _, key := range [][]byte{a, b} {
		for _, part := range substrings(b64(key), 8) {
			assert.NotContains(t, out, part)
		}
		assert.NotContains(t, out, hex.EncodeToString(key)[:16])
		assert.NotContains(t, out, decimalBytes(key[:8]), "decimal byte listing")
		assert.NotContains(t, out, fmt.Sprintf("%#v", key[:8])[len("[]byte{"):30], "Go byte literal")
		assert.NotContains(t, out, string(key[:8]), "raw bytes")
	}
}

func TestKeyring_FormattingAKeyringValueNeverRevealsKeys(t *testing.T) {
	a, b := randomKey(t), randomKey(t)
	k := mustKeyring(t, entries(entry(1, a), entry(2, b)), "2")
	type holder struct {
		contentcrypto.Keyring
		Name string
	}
	type hidden struct {
		keys contentcrypto.Keyring
	}

	out := fmt.Sprintf("%v %+v %#v %s %x %d", *k, *k, *k, *k, *k, *k) +
		fmt.Sprintf("%v %+v %#v", holder{Keyring: *k, Name: "n"}, holder{Keyring: *k}, holder{Keyring: *k}) +
		fmt.Sprintf("%v %+v %#v", hidden{keys: *k}, hidden{keys: *k}, hidden{keys: *k})

	for _, key := range [][]byte{a, b} {
		assertNoKeyMaterial(t, out, key)
	}
}

func assertNoKeyMaterial(t *testing.T, out string, key []byte) {
	t.Helper()
	for _, part := range substrings(b64(key), 8) {
		assert.NotContains(t, out, part, "base64")
	}
	assert.NotContains(t, out, hex.EncodeToString(key[:8]), "hex")
	assert.NotContains(t, out, decimalBytes(key[:6]), "decimal byte listing")
	assert.NotContains(t, out, strings.Trim(fmt.Sprintf("%#v", key[:6])[len("[]byte{"):], "}"), "Go byte literal")
	assert.NotContains(t, out, string(key[:8]), "raw bytes")
}

func TestKeyring_CannotBeSerialized(t *testing.T) {
	k := mustKeyring(t, entry(1, key1), "")

	_, err := json.Marshal(k)
	assert.Error(t, err, "json.Marshal of the keyring")

	_, err = json.Marshal(struct{ Keys *contentcrypto.Keyring }{Keys: k})
	assert.Error(t, err, "json.Marshal of a struct embedding the keyring")

	text, err := k.MarshalText()
	assert.Error(t, err, "MarshalText")
	assert.Empty(t, text)
}

func TestKeyring_CloseLocksEveryOperation(t *testing.T) {
	k, err := contentcrypto.ParseKeyring(entry(1, key1), "")
	require.NoError(t, err)
	w := contentcrypto.NewLocalKeyWrapper(k)
	dek, err := contentcrypto.NewDataKey()
	require.NoError(t, err)
	wk, err := w.Wrap(t.Context(), boardA, 1, dek)
	require.NoError(t, err)

	k.Close()

	_, err = k.Fingerprint(1)
	assert.ErrorIs(t, err, contentcrypto.ErrKeyringClosed, "Fingerprint")
	_, err = w.Wrap(t.Context(), boardA, 1, dek)
	assert.ErrorIs(t, err, contentcrypto.ErrKeyringClosed, "Wrap")
	got, err := w.Unwrap(t.Context(), boardA, wk)
	assert.ErrorIs(t, err, contentcrypto.ErrKeyringClosed, "Unwrap")
	assert.Nil(t, got)
}

func TestGenerateKey_ReturnsParsableDistinctKeysWithMatchingFingerprint(t *testing.T) {
	keyA, fpA, err := contentcrypto.GenerateKey()
	require.NoError(t, err)
	keyB, fpB, err := contentcrypto.GenerateKey()
	require.NoError(t, err)

	rawA, err := base64.StdEncoding.DecodeString(keyA)
	require.NoError(t, err)
	assert.Len(t, rawA, 32)
	assert.NotEqual(t, keyA, keyB)
	assert.NotEqual(t, fpA, fpB)

	for _, tc := range []struct{ key, fp string }{{keyA, fpA}, {keyB, fpB}} {
		k := mustKeyring(t, "1:"+tc.key, "")
		fp, err := k.Fingerprint(1)
		require.NoError(t, err)
		assert.Equal(t, tc.fp, fp)
		assert.NotContains(t, tc.fp, strings.TrimRight(tc.key, "="))
	}
}

func errorsIsAny(err error, targets ...error) bool {
	for _, target := range targets {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// decimalBytes lists the bytes as decimal numbers, the way fmt prints a byte slice with %v.
func decimalBytes(value []byte) string {
	numbers := make([]string, len(value))
	for i, b := range value {
		numbers[i] = strconv.Itoa(int(b))
	}
	return strings.Join(numbers, " ")
}
