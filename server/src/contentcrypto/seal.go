package contentcrypto

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
	"uuid"
)

// Field names the database column a sealed value belongs to; it is part of the associated data.
type Field string

const (
	FieldNoteText          Field = "notes.text"
	FieldBoardName         Field = "boards.name"
	FieldBoardDescription  Field = "boards.description"
	FieldColumnName        Field = "columns.name"
	FieldColumnDescription Field = "columns.description"
)

const (
	formatVersion1 byte = 0x01
	headerSize          = 5
	nonceSize           = 12
	tagSize             = 16
	minSealedSize       = headerSize + nonceSize + tagSize
)

var (
	// ErrUnsupportedFormat is returned for an unknown format version or an input that is too short.
	ErrUnsupportedFormat = errors.New("unsupported encrypted content format")
	// ErrDecrypt is returned when a sealed value cannot be opened: wrong key, wrong context or manipulated data.
	ErrDecrypt = errors.New("unable to decrypt content")
	// ErrEmptyPlaintext is returned when an empty text is sealed.
	ErrEmptyPlaintext = errors.New("empty content cannot be encrypted")
	// ErrInvalidDataKey is returned when a data key does not have 32 bytes.
	ErrInvalidDataKey = errors.New("invalid content data key")
	// ErrNilID is returned when a board or record id is the nil UUID.
	ErrNilID = errors.New("content encryption requires a board and record id")
	// ErrInvalidPlaintext is returned when a text to seal is not valid UTF-8.
	ErrInvalidPlaintext = errors.New("content to encrypt is not valid UTF-8")
	// ErrInvalidVersion is returned when a data key version is zero.
	ErrInvalidVersion = errors.New("invalid content data key version")
	// ErrInvalidField is returned when a field name is empty or longer than 65535 bytes.
	ErrInvalidField = errors.New("invalid content field name")
)

// Seal encrypts plaintext for the given field and record of a board with AES-256-GCM.
// The result is format version (1 byte) || dekVersion (uint32 big-endian) || nonce (12) || ciphertext and tag.
func Seal(dek []byte, dekVersion uint32, field Field, boardID, recordID uuid.UUID, plaintext string) ([]byte, error) {
	if err := checkContext(dek, field, boardID, recordID); err != nil {
		return nil, err
	}
	if dekVersion == 0 {
		return nil, fmt.Errorf("%w: data key version must be positive", ErrInvalidVersion)
	}
	if plaintext == "" {
		return nil, ErrEmptyPlaintext
	}
	if !utf8.ValidString(plaintext) {
		return nil, ErrInvalidPlaintext
	}
	gcm, err := newAEAD(dek)
	if err != nil {
		return nil, err
	}

	out := make([]byte, headerSize+nonceSize, minSealedSize+len(plaintext))
	out[0] = formatVersion1
	binary.BigEndian.PutUint32(out[1:headerSize], dekVersion)
	nonce := out[headerSize:]
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return gcm.Seal(out, nonce, []byte(plaintext), sealAssociatedData(out[:headerSize], field, boardID, recordID)), nil
}

// Open decrypts a value sealed for the given field and record of a board.
func Open(dek []byte, field Field, boardID, recordID uuid.UUID, sealed []byte) (string, error) {
	if err := checkContext(dek, field, boardID, recordID); err != nil {
		return "", err
	}
	if len(sealed) < minSealedSize || sealed[0] != formatVersion1 {
		return "", ErrUnsupportedFormat
	}
	gcm, err := newAEAD(dek)
	if err != nil {
		return "", err
	}
	header := sealed[:headerSize]
	nonce := sealed[headerSize : headerSize+nonceSize]
	plain, err := gcm.Open(nil, nonce, sealed[headerSize+nonceSize:], sealAssociatedData(header, field, boardID, recordID))
	if err != nil {
		return "", ErrDecrypt
	}
	defer Zero(plain)
	if !utf8.Valid(plain) {
		return "", ErrDecrypt
	}
	return string(plain), nil
}

// DataKeyVersion returns the data key version from the header of a sealed value. It reads only the header.
func DataKeyVersion(sealed []byte) (uint32, error) {
	if len(sealed) < headerSize || sealed[0] != formatVersion1 {
		return 0, ErrUnsupportedFormat
	}
	return binary.BigEndian.Uint32(sealed[1:headerSize]), nil
}

// Zero overwrites a buffer with zeros.
func Zero(b []byte) {
	clear(b)
}

func checkContext(dek []byte, field Field, boardID, recordID uuid.UUID) error {
	if len(dek) != keySize {
		return fmt.Errorf("%w: must be %d bytes", ErrInvalidDataKey, keySize)
	}
	if field == "" || len(field) > math.MaxUint16 {
		return ErrInvalidField
	}
	if boardID == uuid.Nil() {
		return fmt.Errorf("%w: board", ErrNilID)
	}
	if recordID == uuid.Nil() {
		return fmt.Errorf("%w: record", ErrNilID)
	}
	return nil
}

// sealAssociatedData is header (5) || len(field) (uint16 big-endian) || field || boardID (16) || recordID (16).
func sealAssociatedData(header []byte, field Field, boardID, recordID uuid.UUID) []byte {
	ad := make([]byte, 0, headerSize+2+len(field)+len(boardID)+len(recordID))
	ad = append(ad, header...)
	ad = binary.BigEndian.AppendUint16(ad, uint16(len(field)))
	ad = append(ad, field...)
	ad = append(ad, boardID[:]...)
	return append(ad, recordID[:]...)
}
