package contentkeys

import (
	"context"
	"time"

	"uuid"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
)

// Service seals and opens field values with the data key of their board.
type Service struct{}

// options are the replaceable dependencies of a Service; zero fields use the defaults.
type options struct {
	// now is the time source of the key cache (default time.Now).
	now func() time.Time
	// newDataKey creates the data key of a new board (default contentcrypto.NewDataKey).
	newDataKey func() ([]byte, error)
	// newWrapper creates the key wrapper for the keyring (default contentcrypto.NewLocalKeyWrapper).
	newWrapper func(*contentcrypto.Keyring) contentcrypto.KeyWrapper
}

// Start runs the startup checks, stores a changed mode together with an audit entry and starts the heartbeat.
// It logs with logger.FromContext(ctx). A failed Start leaves nothing running.
func Start(ctx context.Context, cfg Config, db Database, audit auditlog.Writer) (*Service, error) {
	return start(ctx, cfg, db, audit, options{})
}

func start(ctx context.Context, cfg Config, db Database, audit auditlog.Writer, opts options) (*Service, error) {
	panic("not implemented")
}

// Mode returns the mode the service was started with.
func (s *Service) Mode() Mode {
	panic("not implemented")
}

// Seal encrypts plaintext for the field of the record on the board. It is only allowed in mode on and creates
// the board key on first use.
func (s *Service) Seal(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, plaintext string) ([]byte, error) {
	panic("not implemented")
}

// Open decrypts a sealed value of the field of the record on the board. It is allowed in modes decrypt and on.
// Every failure is returned as an error, never as empty text, and counted.
func (s *Service) Open(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, sealed []byte) (string, error) {
	panic("not implemented")
}

// ForgetBoard removes the key of the board from the cache and overwrites it with zeros.
func (s *Service) ForgetBoard(boardID uuid.UUID) {
	panic("not implemented")
}

// Close stops the heartbeat and waits for it, overwrites all cached keys with zeros and closes the keyring.
// It is safe to call more than once.
func (s *Service) Close() {
	panic("not implemented")
}
