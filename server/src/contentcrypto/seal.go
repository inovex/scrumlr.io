package contentcrypto

import (
	"errors"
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

var (
	// ErrUnsupportedFormat is returned for an unknown format version or an input that is too short.
	ErrUnsupportedFormat = errors.New("unsupported encrypted content format")
	// ErrDecrypt is returned when a sealed value cannot be opened: wrong key, wrong context or manipulated data.
	ErrDecrypt = errors.New("unable to decrypt content")
	// ErrEmptyPlaintext is returned when an empty text is sealed.
	ErrEmptyPlaintext = errors.New("empty content cannot be encrypted")
)

// Seal encrypts plaintext for the given field and record of a board.
func Seal(dek []byte, dekVersion uint32, field Field, boardID, recordID uuid.UUID, plaintext string) ([]byte, error) {
	panic("not implemented")
}

// Open decrypts a value sealed for the given field and record of a board.
func Open(dek []byte, field Field, boardID, recordID uuid.UUID, sealed []byte) (string, error) {
	panic("not implemented")
}

// DataKeyVersion returns the data key version from the header of a sealed value.
func DataKeyVersion(sealed []byte) (uint32, error) {
	panic("not implemented")
}

// Zero overwrites a buffer with zeros.
func Zero(b []byte) {
	panic("not implemented")
}
