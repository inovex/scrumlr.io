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

// checkPlaintextUnlocked refuses a mode that writes plaintext note texts (off and decrypt) while the constraint
// PlaintextLockConstraint is set, because every write of a note would fail until `scrumlr encryption unlock`.
func checkPlaintextUnlocked(ctx context.Context, db Database, mode Mode) error {
	locked, err := db.PlaintextLocked(ctx)
	if err != nil {
		return fmt.Errorf("unable to check the lock of plaintext note texts: %w", err)
	}
	if locked {
		return fmt.Errorf("%w: the constraint %s refuses plaintext notes, which mode %s writes; "+
			"run `scrumlr encryption unlock` first", ErrPlaintextLocked, PlaintextLockConstraint, mode)
	}
	return nil
}

// checkKeyring verifies the keyring against the stored board keys and check values and checks the escrow
// confirmation in mode on. It returns the fingerprints of all keyring versions without a stored check value, which
// are stored together with the mode.
func checkKeyring(ctx context.Context, cfg Config, db Database, ring *contentcrypto.Keyring) ([]DatabaseKeyCheck, error) {
	versions, err := db.KEKVersionsInUse(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to read the key versions of board keys: %w", err)
	}
	for _, v := range versions {
		if !ring.Has(v) {
			return nil, fmt.Errorf("%w: board keys use key version %d, which is not configured", ErrKeyVersionMissing, v)
		}
	}

	checks, err := db.GetKeyChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to read the key check values: %w", err)
	}
	stored := make(map[uint32]string, len(checks))
	for _, c := range checks {
		stored[c.KEKVersion] = c.CheckValue
	}
	var missing []DatabaseKeyCheck
	fingerprints := map[uint32]string{}
	for _, v := range ring.Versions() {
		fp, err := ring.Fingerprint(v)
		if err != nil {
			return nil, err
		}
		fingerprints[v] = fp
		check, ok := stored[v]
		if !ok {
			missing = append(missing, DatabaseKeyCheck{KEKVersion: v, CheckValue: fp})
		} else if check != fp {
			return nil, wrongKey(v)
		}
	}

	if cfg.Mode == ModeOn {
		active := ring.ActiveVersion()
		if strings.TrimSpace(cfg.EscrowConfirmed) != fingerprints[active] {
			return nil, fmt.Errorf("%w: store the keys in a safe place and set the escrow confirmation to %s, the fingerprint "+
				"of the active key version %d (see `scrumlr encryption keygen`)", ErrEscrowNotConfirmed, fingerprints[active], active)
		}
	}
	return missing, nil
}

func wrongKey(version uint32) error {
	return fmt.Errorf("%w: wrong key for version %d", ErrWrongKey, version)
}

// applyMode checks the mode change, stores the missing check values and a changed mode with its audit entry in one
// transaction while holding the lock on the stored mode, so concurrent starts of the same change write a single
// entry and a refused start stores nothing.
func applyMode(ctx context.Context, cfg Config, missing []DatabaseKeyCheck, db Database, audit auditlog.Writer, log *zap.SugaredLogger) error {
	mode := cfg.Mode
	return db.WithModeLock(ctx, func(ctx context.Context, tx bun.IDB, stored Mode) error {
		if stored == "" {
			stored = ModeOff
		}
		if stored != mode && !allowedModeChanges[[2]Mode{stored, mode}] {
			return fmt.Errorf("%w from %s to %s: roll out mode decrypt first", ErrForbiddenModeChange, stored, mode)
		}
		for _, check := range missing {
			got, err := db.InsertKeyCheckTx(ctx, tx, check)
			if err != nil {
				return fmt.Errorf("unable to store the check value of key version %d: %w", check.KEKVersion, err)
			}
			// another instance may have stored its check value first
			if got.CheckValue != check.CheckValue {
				return wrongKey(check.KEKVersion)
			}
		}
		if stored == mode {
			return nil
		}
		if err := db.SetModeTx(ctx, tx, mode); err != nil {
			return fmt.Errorf("unable to store the content encryption mode: %w", err)
		}
		entry := auditlog.EncryptionModeChanged(string(stored), string(mode), cfg.InstanceID)
		if _, err := audit.WriteTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("unable to record the change of the content encryption mode: %w", err)
		}
		log.Infow("content encryption mode changed", "from", stored, "to", mode, "instance", cfg.InstanceID)
		return nil
	})
}
