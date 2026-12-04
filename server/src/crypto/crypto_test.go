package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

func newTestCipher(t *testing.T, fill byte) *Cipher {
	t.Helper()
	c, err := NewCipher(testKey(fill))
	require.NoError(t, err)
	require.NotNil(t, c)
	return c
}

func TestCipher_RoundTripReturnsPlaintext(t *testing.T) {
	c := newTestCipher(t, 1)
	aad := []byte("row-1")

	ciphertext, err := c.Encrypt([]byte("client-secret"), aad)
	require.NoError(t, err)

	plaintext, err := c.Decrypt(ciphertext, aad)
	require.NoError(t, err)
	assert.Equal(t, "client-secret", string(plaintext))
}

func TestCipher_CiphertextDoesNotContainPlaintext(t *testing.T) {
	c := newTestCipher(t, 1)

	ciphertext, err := c.Encrypt([]byte("client-secret"), nil)

	require.NoError(t, err)
	assert.NotContains(t, string(ciphertext), "client-secret")
}

func TestCipher_SamePlaintextEncryptsDifferentlyEachTime(t *testing.T) {
	c := newTestCipher(t, 1)

	first, err := c.Encrypt([]byte("client-secret"), nil)
	require.NoError(t, err)
	second, err := c.Encrypt([]byte("client-secret"), nil)
	require.NoError(t, err)

	assert.NotEqual(t, first, second, "every encryption must use a fresh nonce")
}

func TestCipher_WrongKeyFailsToDecrypt(t *testing.T) {
	ciphertext, err := newTestCipher(t, 1).Encrypt([]byte("client-secret"), nil)
	require.NoError(t, err)

	plaintext, err := newTestCipher(t, 2).Decrypt(ciphertext, nil)

	assert.ErrorIs(t, err, ErrDecrypt)
	assert.Nil(t, plaintext)
}

func TestCipher_ManipulatedCiphertextFailsToDecrypt(t *testing.T) {
	c := newTestCipher(t, 1)
	ciphertext, err := c.Encrypt([]byte("client-secret"), nil)
	require.NoError(t, err)

	for i := range ciphertext {
		manipulated := bytes.Clone(ciphertext)
		manipulated[i] ^= 0x01

		plaintext, err := c.Decrypt(manipulated, nil)

		assert.ErrorIs(t, err, ErrDecrypt, "flipped bit in byte %d must be detected", i)
		assert.Nil(t, plaintext)
	}
}

func TestCipher_OtherAssociatedDataFailsToDecrypt(t *testing.T) {
	c := newTestCipher(t, 1)
	ciphertext, err := c.Encrypt([]byte("client-secret"), []byte("row-1"))
	require.NoError(t, err)

	_, err = c.Decrypt(ciphertext, []byte("row-2"))

	assert.ErrorIs(t, err, ErrDecrypt, "a secret copied to another row must not decrypt")
}

func TestCipher_TruncatedCiphertextFailsToDecrypt(t *testing.T) {
	c := newTestCipher(t, 1)

	for _, ciphertext := range [][]byte{nil, {}, {1, 2, 3}, bytes.Repeat([]byte{0}, 12)} {
		_, err := c.Decrypt(ciphertext, nil)

		assert.ErrorIs(t, err, ErrDecrypt, "ciphertext of length %d", len(ciphertext))
	}
}

func TestNewCipher_WithoutKeyReturnsErrNoKey(t *testing.T) {
	c, err := NewCipher("")

	assert.ErrorIs(t, err, ErrNoKey)
	assert.Nil(t, c)
}

func TestNewCipher_RejectsMalformedKeys(t *testing.T) {
	tests := []struct {
		name string
		key  string
	}{
		{name: "not base64", key: "this is not base64!"},
		{name: "16 bytes", key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16))},
		{name: "31 bytes", key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 31))},
		{name: "33 bytes", key: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 33))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := NewCipher(tt.key)

			assert.ErrorIs(t, err, ErrInvalidKey)
			assert.Nil(t, c)
		})
	}
}

func TestNewCipher_AcceptsKeyWithSurroundingWhitespace(t *testing.T) {
	c, err := NewCipher("  " + testKey(3) + "\n")

	require.NoError(t, err)
	assert.NotNil(t, c)
}
