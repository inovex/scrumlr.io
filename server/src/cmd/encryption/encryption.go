// Package encryption is the command line for the content encryption: create keys, report the status, encrypt and
// decrypt the stored notes, rewrap board keys and lock or unlock plaintext note texts.
package encryption

import (
	"context"
	"time"

	"github.com/urfave/cli/v3"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/notes"
)

// Backend is what the encryption commands need from the database. Tests replace it.
type Backend interface {
	// StoredMode returns the mode stored by the server that started last.
	StoredMode(ctx context.Context) (contentkeys.Mode, error)
	// Status reports the content encryption; keyring may be nil.
	Status(ctx context.Context, keyring *contentcrypto.Keyring) (contentkeys.StatusReport, error)
	// PlaintextLock returns the state of the constraint that refuses plaintext note texts.
	PlaintextLock(ctx context.Context) (notes.PlaintextLockState, error)
	// Rewrap wraps the board keys anew with the active key of keyring.
	Rewrap(ctx context.Context, keyring *contentcrypto.Keyring, opts contentkeys.RewrapOptions) (contentkeys.RewrapResult, error)
	// EncryptNotes encrypts the plaintext notes with the keys of keys.
	EncryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error)
	// DecryptNotes stores the encrypted notes as plaintext with the keys of keys.
	DecryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error)
	// DeleteBoardKeys deletes all board keys once no note is encrypted.
	DeleteBoardKeys(ctx context.Context) (int, error)
	// LockPlaintext sets the constraint that refuses plaintext note texts.
	LockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error)
	// UnlockPlaintext removes the constraint that refuses plaintext note texts.
	UnlockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error)
	// WriteAudit records an entry in the audit log.
	WriteAudit(ctx context.Context, entry auditlog.Entry) error
	// Close closes the database connection.
	Close() error
}

// newBackend opens the database from the global database flags of cmd. Tests replace it.
var newBackend = func(ctx context.Context, cmd *cli.Command) (Backend, error) {
	panic("not implemented")
}

// Command returns the "encryption" command with its sub commands.
func Command() *cli.Command {
	panic("not implemented")
}
