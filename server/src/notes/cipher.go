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
