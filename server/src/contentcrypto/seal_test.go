package contentcrypto_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf8"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

const (
	headerSize = 5
	nonceSize  = 12
	tagSize    = 16
	minSealed  = headerSize + nonceSize + tagSize
)

var (
	noteA = uuid.MustParse("0b9f8e7d-6c5b-4a39-8281-7f6e5d4c3b2a")
	noteB = uuid.MustParse("a1b2c3d4-e5f6-4789-9abc-def012345678")
)

func mustSeal(t *testing.T, dek []byte, version uint32, field contentcrypto.Field, board, record uuid.UUID, text string) []byte {
	t.Helper()
	sealed, err := contentcrypto.Seal(dek, version, field, board, record, text)
	require.NoError(t, err)
	return sealed
}

func TestFieldNames(t *testing.T) {
	assert.Equal(t, contentcrypto.Field("notes.text"), contentcrypto.FieldNoteText)
	assert.Equal(t, contentcrypto.Field("boards.name"), contentcrypto.FieldBoardName)
	assert.Equal(t, contentcrypto.Field("boards.description"), contentcrypto.FieldBoardDescription)
	assert.Equal(t, contentcrypto.Field("columns.name"), contentcrypto.FieldColumnName)
	assert.Equal(t, contentcrypto.Field("columns.description"), contentcrypto.FieldColumnDescription)
}

func TestSealOpen_RoundTrip(t *testing.T) {
	long := ""
	for utf8.RuneCountInString(long) < 2048 {
		long += "Retro ä 🎉 "
	}
	long = string([]rune(long)[:2048])

	tests := []struct {
		name string
		text string
	}{
		{name: "ascii", text: "What went well?"},
		{name: "umlauts", text: "Größere Übergaben, schöne Äpfel"},
		{name: "emoji", text: "🎉👍🏽 ship it 🚀"},
		{name: "2048 characters", text: long},
		{name: "single character", text: "x"},
		{name: "line breaks and markdown", text: "- one\n- two\r\n**bold**"},
	}
	dek := newDEK(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, tt.text)

			got, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, sealed)

			require.NoError(t, err)
			assert.Equal(t, tt.text, got)
			if len(tt.text) >= 8 {
				assert.False(t, bytes.Contains(sealed, []byte(tt.text)), "sealed value must not contain the plaintext")
			}
		})
	}
}

func TestSeal_WritesTheDocumentedFormat(t *testing.T) {
	dek := newDEK(t)
	for _, tc := range []struct {
		version uint32
		text    string
	}{
		{version: 1, text: "a"},
		{version: 0x01020304, text: "Größe 🎉"},
		{version: 0xFFFFFFFF, text: strings.Repeat("z", 300)},
	} {
		sealed := mustSeal(t, dek, tc.version, contentcrypto.FieldNoteText, boardA, noteA, tc.text)

		require.Len(t, sealed, headerSize+nonceSize+len(tc.text)+tagSize, "version %d", tc.version)
		assert.Equal(t, byte(0x01), sealed[0], "format version")
		assert.Equal(t, tc.version, binary.BigEndian.Uint32(sealed[1:5]), "data key version, big-endian")

		got, err := contentcrypto.DataKeyVersion(sealed)
		require.NoError(t, err)
		assert.Equal(t, tc.version, got)
	}
}

func TestSeal_UsesTheDocumentedAssociatedData(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 3, contentcrypto.FieldColumnName, boardA, noteA, "Went well")

	got, err := openPerContract(dek, contentcrypto.FieldColumnName, boardA, noteA, sealed)

	require.NoError(t, err, "a sealed value must open with AES-256-GCM and the documented associated data")
	assert.Equal(t, "Went well", string(got))
}

func TestOpen_AcceptsValuesSealedWithTheDocumentedFormat(t *testing.T) {
	dek := newDEK(t)
	sealed := sealPerContract(t, dek, 42, contentcrypto.FieldNoteText, boardA, noteA, []byte("Größe 🎉"))

	got, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, sealed)

	require.NoError(t, err)
	assert.Equal(t, "Größe 🎉", got)
}

func TestSeal_UsesAFreshNonceEachTime(t *testing.T) {
	dek := newDEK(t)

	a := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "same text")
	b := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "same text")

	assert.NotEqual(t, a, b)
	assert.NotEqual(t, a[headerSize:headerSize+nonceSize], b[headerSize:headerSize+nonceSize], "nonces must differ")
}

func TestOpen_RejectsAnotherContext(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "secret retro note")

	tests := []struct {
		name   string
		dek    []byte
		field  contentcrypto.Field
		board  uuid.UUID
		record uuid.UUID
	}{
		{name: "another field", dek: dek, field: contentcrypto.FieldColumnName, board: boardA, record: noteA},
		{name: "another reserved field", dek: dek, field: contentcrypto.FieldBoardDescription, board: boardA, record: noteA},
		{name: "field name with a different suffix", dek: dek, field: contentcrypto.Field("notes.textx"), board: boardA, record: noteA},
		{name: "another board", dek: dek, field: contentcrypto.FieldNoteText, board: boardB, record: noteA},
		{name: "another record", dek: dek, field: contentcrypto.FieldNoteText, board: boardA, record: noteB},
		{name: "board and record swapped", dek: dek, field: contentcrypto.FieldNoteText, board: noteA, record: boardA},
		{name: "another data key", dek: newDEK(t), field: contentcrypto.FieldNoteText, board: boardA, record: noteA},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := contentcrypto.Open(tt.dek, tt.field, tt.board, tt.record, sealed)

			assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
			assert.Empty(t, got)
		})
	}
}

func TestOpen_RejectsAManipulatedDataKeyVersion(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 5, contentcrypto.FieldNoteText, boardA, noteA, "secret retro note")

	for i := 1; i < headerSize; i++ {
		manipulated := bytes.Clone(sealed)
		manipulated[i] ^= 0x01

		_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, manipulated)
		assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "header byte %d changed", i)
	}
}

func TestOpen_RejectsEveryFlippedBitInNonceCiphertextAndTag(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "secret retro note")

	for i := headerSize; i < len(sealed); i++ {
		for _, bit := range []uint{uint(i % 8), uint((i + 3) % 8)} {
			manipulated := bytes.Clone(sealed)
			manipulated[i] ^= 1 << bit

			got, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, manipulated)
			assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "bit %d of byte %d flipped", bit, i)
			assert.Empty(t, got)
		}
	}
}

func TestOpen_RejectsTruncatedValues(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "secret retro note")

	for n := len(sealed) - 1; n >= minSealed; n-- {
		_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, bytes.Clone(sealed[:n]))
		assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "truncated to %d bytes", n)
	}
	for n := minSealed - 1; n >= 0; n-- {
		_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, bytes.Clone(sealed[:n]))
		assert.ErrorIs(t, err, contentcrypto.ErrUnsupportedFormat, "truncated below the minimum to %d bytes", n)
	}
	_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, nil)
	assert.ErrorIs(t, err, contentcrypto.ErrUnsupportedFormat, "nil")
}

func TestOpen_RejectsUnknownFormatVersions(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "secret retro note")

	for _, version := range []byte{0x00, 0x02, 0x7F, 0xFF} {
		manipulated := bytes.Clone(sealed)
		manipulated[0] = version

		_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, manipulated)
		assert.ErrorIs(t, err, contentcrypto.ErrUnsupportedFormat, "format version %#x", version)

		_, err = contentcrypto.DataKeyVersion(manipulated)
		assert.ErrorIs(t, err, contentcrypto.ErrUnsupportedFormat, "DataKeyVersion with format version %#x", version)
	}
}

func TestOpen_RejectsInvalidUTF8(t *testing.T) {
	dek := newDEK(t)
	sealed := sealPerContract(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, []byte{'o', 'k', 0xff, 0xfe})

	got, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, noteA, sealed)

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt)
	assert.Empty(t, got)
}

func TestDataKeyVersion_ReadsOnlyTheHeader(t *testing.T) {
	header := []byte{0x01, 0x00, 0x00, 0x01, 0x00}

	got, err := contentcrypto.DataKeyVersion(header)

	require.NoError(t, err)
	assert.Equal(t, uint32(256), got)
}

func TestDataKeyVersion_RejectsInputsShorterThanTheHeader(t *testing.T) {
	for _, input := range [][]byte{nil, {}, {0x01}, {0x01, 0x00, 0x00, 0x01}} {
		_, err := contentcrypto.DataKeyVersion(input)
		assert.ErrorIs(t, err, contentcrypto.ErrUnsupportedFormat, "input %x", input)
	}
}

func TestSeal_RejectsEmptyPlaintext(t *testing.T) {
	sealed, err := contentcrypto.Seal(newDEK(t), 1, contentcrypto.FieldNoteText, boardA, noteA, "")

	assert.ErrorIs(t, err, contentcrypto.ErrEmptyPlaintext)
	assert.Nil(t, sealed)
}

func TestSeal_RejectsNilIDs(t *testing.T) {
	dek := newDEK(t)

	_, err := contentcrypto.Seal(dek, 1, contentcrypto.FieldNoteText, uuid.Nil(), noteA, "text")
	assert.Error(t, err, "nil board")
	_, err = contentcrypto.Seal(dek, 1, contentcrypto.FieldNoteText, boardA, uuid.Nil(), "text")
	assert.Error(t, err, "nil record")
}

func TestOpen_RejectsNilIDs(t *testing.T) {
	dek := newDEK(t)
	sealed := mustSeal(t, dek, 1, contentcrypto.FieldNoteText, boardA, noteA, "text")

	_, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, uuid.Nil(), noteA, sealed)
	assert.Error(t, err, "nil board")
	_, err = contentcrypto.Open(dek, contentcrypto.FieldNoteText, boardA, uuid.Nil(), sealed)
	assert.Error(t, err, "nil record")
}

func TestSeal_RejectsDataKeysThatAreNot32Bytes(t *testing.T) {
	for _, n := range []int{0, 16, 24, 31, 33} {
		_, err := contentcrypto.Seal(make([]byte, n), 1, contentcrypto.FieldNoteText, boardA, noteA, "text")
		assert.Error(t, err, "data key with %d bytes", n)
	}
}

func TestZero_OverwritesTheBuffer(t *testing.T) {
	buf := []byte{1, 2, 3, 0xff, 0x80}

	contentcrypto.Zero(buf)

	assert.Equal(t, make([]byte, 5), buf)
	assert.NotPanics(t, func() { contentcrypto.Zero(nil) })
}

// associatedData builds the documented associated data:
// header (5) || len(field) (uint16 big-endian) || field || boardID (16) || recordID (16).
func associatedData(header []byte, field contentcrypto.Field, boardID, recordID uuid.UUID) []byte {
	ad := bytes.Clone(header)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(field)))
	ad = append(ad, field...)
	ad = append(ad, boardID[:]...)
	return append(ad, recordID[:]...)
}

func newGCM(t *testing.T, dek []byte) cipher.AEAD {
	t.Helper()
	block, err := aes.NewCipher(dek)
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	return gcm
}

func sealPerContract(t *testing.T, dek []byte, version uint32, field contentcrypto.Field, boardID, recordID uuid.UUID, plaintext []byte) []byte {
	t.Helper()
	header := binary.BigEndian.AppendUint32([]byte{0x01}, version)
	nonce := make([]byte, nonceSize)
	_, err := rand.Read(nonce)
	require.NoError(t, err)
	out := append(bytes.Clone(header), nonce...)
	return newGCM(t, dek).Seal(out, nonce, plaintext, associatedData(header, field, boardID, recordID))
}

func openPerContract(dek []byte, field contentcrypto.Field, boardID, recordID uuid.UUID, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < minSealed {
		return nil, contentcrypto.ErrUnsupportedFormat
	}
	header := sealed[:headerSize]
	nonce := sealed[headerSize : headerSize+nonceSize]
	return gcm.Open(nil, nonce, sealed[headerSize+nonceSize:], associatedData(header, field, boardID, recordID))
}

func TestSeal_RejectsInvalidUTF8(t *testing.T) {
	sealed, err := contentcrypto.Seal(newDEK(t), 1, contentcrypto.FieldNoteText, boardA, noteA, "a\xffb")

	assert.ErrorIs(t, err, contentcrypto.ErrInvalidPlaintext)
	assert.Nil(t, sealed)
}

func TestSeal_RejectsDataKeyVersionZero(t *testing.T) {
	sealed, err := contentcrypto.Seal(newDEK(t), 0, contentcrypto.FieldNoteText, boardA, noteA, "text")

	assert.ErrorIs(t, err, contentcrypto.ErrInvalidVersion)
	assert.Nil(t, sealed)
}
