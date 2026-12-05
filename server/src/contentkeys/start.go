package contentkeys

import (
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"github.com/uptrace/bun"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
)

// allowedModeChanges are the mode changes between two starts; every other change is refused.
var allowedModeChanges = map[[2]Mode]bool{
	{ModeOff, ModeDecrypt}: true,
	{ModeDecrypt, ModeOn}:  true,
	{ModeOn, ModeDecrypt}:  true,
	{ModeDecrypt, ModeOff}: true,
}

// checkOff refuses mode off while board keys or encrypted notes exist.
func checkOff(ctx context.Context, db Database) error {
	versions, err := db.KEKVersionsInUse(ctx)
	if err != nil {
		return fmt.Errorf("unable to read the key versions of board keys: %w", err)
	}
	encrypted := len(versions) > 0
	if !encrypted {
		encrypted, err = db.HasEncryptedNotes(ctx)
		if err != nil {
			return fmt.Errorf("unable to check for encrypted notes: %w", err)
		}
	}
	if encrypted {
		return fmt.Errorf("%w: run `scrumlr encryption decrypt` first or set mode decrypt", ErrEncryptedDataPresent)
	}
	return nil
}

// checkKeyring verifies the keyring against the stored board keys and check values, stores missing check values
// and checks the escrow confirmation in mode on.
func checkKeyring(ctx context.Context, cfg Config, db Database, ring *contentcrypto.Keyring) error {
	versions, err := db.KEKVersionsInUse(ctx)
	if err != nil {
		return fmt.Errorf("unable to read the key versions of board keys: %w", err)
	}
	for _, v := range versions {
		if !ring.Has(v) {
			return fmt.Errorf("%w: board keys use key version %d, which is not configured", ErrKeyVersionMissing, v)
		}
	}

	checks, err := db.GetKeyChecks(ctx)
	if err != nil {
		return fmt.Errorf("unable to read the key check values: %w", err)
	}
	stored := make(map[uint32]string, len(checks))
	for _, c := range checks {
		stored[c.KEKVersion] = c.CheckValue
	}
	fingerprints := map[uint32]string{}
	for _, v := range ring.Versions() {
		fp, err := ring.Fingerprint(v)
		if err != nil {
			return err
		}
		fingerprints[v] = fp
		if check, ok := stored[v]; ok && check != fp {
			return wrongKey(v)
		}
	}

	if cfg.Mode == ModeOn {
		active := ring.ActiveVersion()
		if strings.TrimSpace(cfg.EscrowConfirmed) != fingerprints[active] {
			return fmt.Errorf("%w: store the keys in a safe place and set the escrow confirmation to %s, the fingerprint "+
				"of the active key version %d (see `scrumlr encryption keygen`)", ErrEscrowNotConfirmed, fingerprints[active], active)
		}
	}

	for _, v := range ring.Versions() {
		if _, ok := stored[v]; ok {
			continue
		}
		check, err := db.InsertKeyCheckTx(ctx, nil, DatabaseKeyCheck{KEKVersion: v, CheckValue: fingerprints[v]})
		if err != nil {
			return fmt.Errorf("unable to store the check value of key version %d: %w", v, err)
		}
		// another instance may have stored its check value first
		if check.CheckValue != fingerprints[v] {
			return wrongKey(v)
		}
	}
	return nil
}

func wrongKey(version uint32) error {
	return fmt.Errorf("%w: wrong key for version %d", ErrWrongKey, version)
}

// applyMode stores a changed mode together with its audit entry while holding the lock on the stored mode, so
// concurrent starts of the same change write a single entry.
func applyMode(ctx context.Context, mode Mode, db Database, audit auditlog.Writer, log *zap.SugaredLogger) error {
	return db.WithModeLock(ctx, func(ctx context.Context, tx bun.IDB, stored Mode) error {
		if stored == "" {
			stored = ModeOff
		}
		if stored == mode {
			return nil
		}
		if !allowedModeChanges[[2]Mode{stored, mode}] {
			return fmt.Errorf("%w from %s to %s: roll out mode decrypt first", ErrForbiddenModeChange, stored, mode)
		}
		if err := db.SetModeTx(ctx, tx, mode); err != nil {
			return fmt.Errorf("unable to store the content encryption mode: %w", err)
		}
		if _, err := audit.WriteTx(ctx, tx, auditlog.EncryptionModeChanged(string(stored), string(mode))); err != nil {
			return fmt.Errorf("unable to record the change of the content encryption mode: %w", err)
		}
		log.Infow("content encryption mode changed", "from", stored, "to", mode)
		return nil
	})
}
