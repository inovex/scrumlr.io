package contentcrypto_test

import (
	"bytes"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

var (
	boardA = uuid.MustParse("6f0a3c6e-4a5b-4c1d-9e2f-0a1b2c3d4e5f")
	boardB = uuid.MustParse("1d2c3b4a-5e6f-4a1b-8c2d-3e4f5a6b7c8d")
)

func newDEK(t *testing.T) []byte {
	t.Helper()
	dek, err := contentcrypto.NewDataKey()
	require.NoError(t, err)
	return dek
}

func TestNewDataKey_ReturnsDistinctRandom32ByteKeys(t *testing.T) {
	a := newDEK(t)
	b := newDEK(t)

	assert.Len(t, a, 32)
	assert.Len(t, b, 32)
	assert.NotEqual(t, a, b)
	assert.NotEqual(t, make([]byte, 32), a)
}

func TestLocalKeyWrapper_RoundTrip(t *testing.T) {
	k := mustKeyring(t, entries(entry(1, key1), entry(2, key2)), "2")
	w := contentcrypto.NewLocalKeyWrapper(k)
	dek := newDEK(t)
	original := bytes.Clone(dek)

	wk, err := w.Wrap(t.Context(), boardA, 1, dek)
	require.NoError(t, err)

	assert.Equal(t, uint32(2), wk.KEKVersion, "new wraps use the active version")
	assert.Equal(t, uint32(1), wk.DEKVersion, "the wrapped key records the data key version")
	assert.Equal(t, original, dek, "Wrap must not modify the data key")
	assert.False(t, bytes.Contains(wk.Ciphertext, dek), "wrapped key must not contain the data key")

	got, err := w.Unwrap(t.Context(), boardA, wk)
	require.NoError(t, err)
	assert.Equal(t, dek, got)
}

func TestLocalKeyWrapper_ReportsKeyringVersions(t *testing.T) {
	k := mustKeyring(t, entries(entry(3, key3), entry(1, key1)), "1")
	w := contentcrypto.NewLocalKeyWrapper(k)

	assert.Equal(t, uint32(1), w.ActiveVersion())
	assert.Equal(t, []uint32{1, 3}, w.Versions())
}

func TestLocalKeyWrapper_WrapsTheSameKeyDifferentlyEachTime(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	dek := newDEK(t)

	a, err := w.Wrap(t.Context(), boardA, 1, dek)
	require.NoError(t, err)
	b, err := w.Wrap(t.Context(), boardA, 1, dek)
	require.NoError(t, err)

	assert.NotEqual(t, a.Ciphertext, b.Ciphertext)
}

func TestLocalKeyWrapper_UnwrapRejectsAnotherBoard(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	wk, err := w.Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	got, err := w.Unwrap(t.Context(), boardB, wk)

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
	assert.Nil(t, got)
}

func TestLocalKeyWrapper_UnwrapRejectsAnUnknownKeyVersion(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	wk, err := w.Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	wk.KEKVersion = 99
	got, err := w.Unwrap(t.Context(), boardA, wk)

	assert.ErrorIs(t, err, contentcrypto.ErrUnknownKeyVersion)
	assert.Nil(t, got)
}

func TestLocalKeyWrapper_UnwrapRejectsAnotherKnownKeyVersion(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entries(entry(1, key1), entry(2, key2)), "2"))
	wk, err := w.Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	wk.KEKVersion = 1
	got, err := w.Unwrap(t.Context(), boardA, wk)

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
	assert.Nil(t, got)
}

func TestLocalKeyWrapper_KeyVersionIsBoundEvenWhenKeysAreEqual(t *testing.T) {
	// The same key material under two versions: only the associated data can tell them apart.
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entries(entry(1, key1), entry(2, key1)), "2"))
	wk, err := w.Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	wk.KEKVersion = 1
	_, err = w.Unwrap(t.Context(), boardA, wk)

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
}

func TestLocalKeyWrapper_UnwrapRejectsAKeyWithTheSameVersionButOtherMaterial(t *testing.T) {
	wk, err := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), "")).Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	_, err = contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key2), "")).Unwrap(t.Context(), boardA, wk)

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
}

func TestLocalKeyWrapper_UnwrapRejectsManipulatedCiphertext(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	wk, err := w.Wrap(t.Context(), boardA, 1, newDEK(t))
	require.NoError(t, err)

	for i := range wk.Ciphertext {
		manipulated := contentcrypto.WrappedKey{KEKVersion: wk.KEKVersion, Ciphertext: bytes.Clone(wk.Ciphertext)}
		manipulated.Ciphertext[i] ^= 1 << (i % 8)

		_, err := w.Unwrap(t.Context(), boardA, manipulated)
		assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "bit flipped at byte %d", i)
	}
	for _, n := range []int{0, 1, 12, len(wk.Ciphertext) - 1} {
		truncated := contentcrypto.WrappedKey{KEKVersion: wk.KEKVersion, Ciphertext: bytes.Clone(wk.Ciphertext[:n])}

		_, err := w.Unwrap(t.Context(), boardA, truncated)
		assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "truncated to %d bytes", n)
	}
}

func TestLocalKeyWrapper_WrapRequiresA32ByteDataKey(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))

	for _, n := range []int{0, 16, 31, 33, 64} {
		_, err := w.Wrap(t.Context(), boardA, 1, make([]byte, n))
		assert.Error(t, err, "data key with %d bytes", n)
	}
	_, err := w.Wrap(t.Context(), boardA, 1, nil)
	assert.Error(t, err, "nil data key")
}

func TestLocalKeyWrapper_KeysWrappedBeforeRotationStayReadable(t *testing.T) {
	dek := newDEK(t)
	before := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	old, err := before.Wrap(t.Context(), boardA, 1, dek)
	require.NoError(t, err)
	require.Equal(t, uint32(1), old.KEKVersion)

	after := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entries(entry(1, key1), entry(2, key2)), "2"))

	got, err := after.Unwrap(t.Context(), boardA, old)
	require.NoError(t, err)
	assert.Equal(t, dek, got)

	rewrapped, err := after.Wrap(t.Context(), boardA, 1, got)
	require.NoError(t, err)
	assert.Equal(t, uint32(2), rewrapped.KEKVersion)

	_, err = before.Unwrap(t.Context(), boardA, rewrapped)
	assert.ErrorIs(t, err, contentcrypto.ErrUnknownKeyVersion, "the old keyring does not know the new version")
}

func TestLocalKeyWrapper_DataKeyVersionIsBoundToTheWrappedKey(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))
	dek := newDEK(t)
	wk, err := w.Wrap(t.Context(), boardA, 7, dek)
	require.NoError(t, err)
	require.Equal(t, uint32(7), wk.DEKVersion)

	got, err := w.Unwrap(t.Context(), boardA, wk)
	require.NoError(t, err)
	assert.Equal(t, dek, got)

	for _, v := range []uint32{6, 8, 1 << 24, 0} {
		manipulated := contentcrypto.WrappedKey{KEKVersion: wk.KEKVersion, DEKVersion: v, Ciphertext: bytes.Clone(wk.Ciphertext)}

		got, err := w.Unwrap(t.Context(), boardA, manipulated)
		assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "data key version changed to %d", v)
		assert.Nil(t, got)
	}
}

func TestLocalKeyWrapper_WrapRejectsDataKeyVersionZero(t *testing.T) {
	w := contentcrypto.NewLocalKeyWrapper(mustKeyring(t, entry(1, key1), ""))

	wk, err := w.Wrap(t.Context(), boardA, 0, newDEK(t))

	assert.ErrorIs(t, err, contentcrypto.ErrInvalidVersion)
	assert.Empty(t, wk.Ciphertext)
}

func TestNewLocalKeyWrapper_PanicsWithoutKeyring(t *testing.T) {
	assert.Panics(t, func() { contentcrypto.NewLocalKeyWrapper(nil) })
}
