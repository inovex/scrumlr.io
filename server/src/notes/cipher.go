package notes

import (
	"context"

	"uuid"

	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
)

// NoteTextCipher seals and opens note texts with the data key of their board. *contentkeys.Service implements it.
//
// Mode decides how note texts are written: in mode on a text is stored only as ciphertext (text_enc), in the modes
// off and decrypt only as plaintext (text). Seal and Open bind a value to the field, the board and the note id.
type NoteTextCipher interface {
	Mode() contentkeys.Mode
	Seal(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, plaintext string) ([]byte, error)
	Open(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, sealed []byte) (string, error)
}

// PlaintextCipher is the cipher of an instance without content encryption (mode off): it stores note texts as
// plaintext and opens nothing.
type PlaintextCipher struct{}

// Mode is off.
func (PlaintextCipher) Mode() contentkeys.Mode { return contentkeys.ModeOff }

// Seal fails: in mode off nothing is encrypted.
func (PlaintextCipher) Seal(context.Context, contentcrypto.Field, uuid.UUID, uuid.UUID, string) ([]byte, error) {
	return nil, contentkeys.ErrNotWriting
}

// Open fails: in mode off there are no keys.
func (PlaintextCipher) Open(context.Context, contentcrypto.Field, uuid.UUID, uuid.UUID, []byte) (string, error) {
	return "", contentkeys.ErrEncryptionOff
}
