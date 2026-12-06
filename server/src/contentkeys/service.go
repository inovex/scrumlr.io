package contentkeys

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"uuid"

	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/logger"
)

// newDEKVersion is the data key version of a new board key.
const newDEKVersion = 1

// loadTimeout bounds a shared load of a board key, which does not end when a single waiting caller gives up.
const loadTimeout = 10 * time.Second

// maxKeyAttempts bounds the retries when a loaded key is evicted before it could be used.
const maxKeyAttempts = 100

// Service seals and opens field values with the data key of their board.
type Service struct {
	mode    Mode
	db      Database
	ring    *contentcrypto.Keyring
	wrapper contentcrypto.KeyWrapper
	cache   *keyCache
	flights singleflight.Group
	log     *zap.SugaredLogger

	newDataKey func() ([]byte, error)

	// life is held for reading by every Seal and Open and for writing by Close, so Close never overwrites a key
	// that is in use.
	life   sync.RWMutex
	closed bool

	stopHeartbeat context.CancelFunc
	heartbeatDone chan struct{}
	closeOnce     sync.Once
}

// options are the replaceable dependencies of a Service; zero fields use the defaults.
type options struct {
	// now is the time source of the key cache (default time.Now).
	now func() time.Time
	// newDataKey creates the data key of a new board (default contentcrypto.NewDataKey).
	newDataKey func() ([]byte, error)
	// newWrapper creates the key wrapper for the keyring (default contentcrypto.NewLocalKeyWrapper).
	newWrapper func(*contentcrypto.Keyring) contentcrypto.KeyWrapper
	// hostname names the replica when no instance id is configured (default os.Hostname).
	hostname func() (string, error)
}

// Start runs the startup checks, stores a changed mode together with an audit entry and starts the heartbeat.
// It logs with logger.FromContext(ctx). A failed Start leaves nothing running.
func Start(ctx context.Context, cfg Config, db Database, audit auditlog.Writer) (*Service, error) {
	return start(ctx, cfg, db, audit, options{})
}

func start(ctx context.Context, cfg Config, db Database, audit auditlog.Writer, opts options) (*Service, error) {
	cfg, opts, err := withDefaults(cfg, opts)
	if err != nil {
		return nil, err
	}
	log := logger.FromContext(ctx)

	var ring *contentcrypto.Keyring
	var missing []DatabaseKeyCheck
	if cfg.Mode == ModeOff {
		if cfg.Keys != "" || cfg.KeysFile != "" {
			log.Warnw("content encryption keys are configured but content encryption is off; the keys are not used")
		}
		if err := checkOff(ctx, db); err != nil {
			return nil, err
		}
		if err := checkPlaintextUnlocked(ctx, db, cfg.Mode); err != nil {
			return nil, err
		}
	} else {
		ring, err = LoadKeyring(cfg)
		if err != nil {
			return nil, err
		}
		if ring == nil {
			return nil, fmt.Errorf("%w: mode %s needs the keys or the keys file", ErrKeyringRequired, cfg.Mode)
		}
		missing, err = checkKeyring(ctx, cfg, db, ring)
		if err == nil && cfg.Mode == ModeDecrypt {
			err = checkPlaintextUnlocked(ctx, db, cfg.Mode)
		}
		if err != nil {
			ring.Close()
			return nil, err
		}
	}

	if err := applyMode(ctx, cfg, missing, db, audit, log); err != nil {
		if ring != nil {
			ring.Close()
		}
		return nil, err
	}
	if cfg.Mode == ModeDecrypt {
		log.Warnw("content encryption is in mode decrypt: encrypted contents are read, new contents are stored as plaintext")
	}

	s := &Service{
		mode:       cfg.Mode,
		db:         db,
		ring:       ring,
		cache:      newKeyCache(cfg.CacheTTL, cfg.CacheSize, opts.now),
		log:        log,
		newDataKey: opts.newDataKey,
	}
	if ring != nil {
		s.wrapper = opts.newWrapper(ring)
	}
	s.startHeartbeat(ctx, cfg)
	return s, nil
}

func withDefaults(cfg Config, opts options) (Config, options, error) {
	mode, err := ParseMode(string(cfg.Mode))
	if err != nil {
		return cfg, opts, err
	}
	cfg.Mode = mode
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = DefaultCacheTTL
	}
	if cfg.CacheSize <= 0 {
		cfg.CacheSize = DefaultCacheSize
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = DefaultHeartbeatInterval
	}
	if opts.hostname == nil {
		opts.hostname = os.Hostname
	}
	if cfg.InstanceID == "" {
		// in a container the hostname is the pod or container name
		if name, err := opts.hostname(); err == nil && name != "" {
			cfg.InstanceID = name
		} else {
			cfg.InstanceID = uuid.New().String()
		}
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	if opts.newDataKey == nil {
		opts.newDataKey = contentcrypto.NewDataKey
	}
	if opts.newWrapper == nil {
		opts.newWrapper = contentcrypto.NewLocalKeyWrapper
	}
	return cfg, opts, nil
}

// Mode returns the mode the service was started with.
func (s *Service) Mode() Mode {
	return s.mode
}

// Seal encrypts plaintext for the field of the record on the board. It is only allowed in mode on and creates
// the board key on first use.
func (s *Service) Seal(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, plaintext string) ([]byte, error) {
	s.life.RLock()
	defer s.life.RUnlock()
	if s.closed {
		return nil, ErrClosed
	}
	if s.mode != ModeOn {
		return nil, ErrNotWriting
	}
	if plaintext == "" {
		return nil, contentcrypto.ErrEmptyPlaintext
	}

	var sealed []byte
	var sealErr error
	err := s.withKey(ctx, boardID, true, func(dek []byte, dekVersion uint32) {
		sealed, sealErr = contentcrypto.Seal(dek, dekVersion, field, boardID, recordID, plaintext)
	})
	if err != nil {
		return nil, err
	}
	if sealErr != nil {
		return nil, sealErr
	}
	return sealed, nil
}

// Open decrypts a sealed value of the field of the record on the board. It is allowed in modes decrypt and on.
// Every failure is returned as an error, never as empty text, and counted.
func (s *Service) Open(ctx context.Context, field contentcrypto.Field, boardID, recordID uuid.UUID, sealed []byte) (string, error) {
	s.life.RLock()
	defer s.life.RUnlock()
	if s.closed {
		return "", ErrClosed
	}
	if s.mode == ModeOff {
		return "", ErrEncryptionOff
	}

	var opened string
	var openErr error
	err := s.withKey(ctx, boardID, false, func(dek []byte, _ uint32) {
		opened, openErr = contentcrypto.Open(dek, field, boardID, recordID, sealed)
	})
	if err != nil {
		return "", err
	}
	if openErr != nil {
		decryptFailuresCounter.Add(ctx, 1)
		return "", openErr
	}
	return opened, nil
}

// withKey runs fn with the data key of the board, loading it into the cache when needed. With create, a
// missing key is created; otherwise ErrBoardKeyMissing is returned.
//
// Concurrent callers share one load per board. The load is detached from the cancellation of the caller that
// started it and bounded by loadTimeout; every caller stops waiting when its own context ends.
func (s *Service) withKey(ctx context.Context, board uuid.UUID, create bool, fn func(dek []byte, dekVersion uint32)) error {
	if k := s.cache.get(board); k != nil && k.use(fn) {
		cacheHitsCounter.Add(ctx, 1)
		return nil
	}
	cacheMissesCounter.Add(ctx, 1)

	flight := "r" + board.String()
	if create {
		flight = "w" + board.String()
	}
	loadCtx := context.WithoutCancel(ctx)
	for range maxKeyAttempts {
		result := s.flights.DoChan(flight, func() (any, error) {
			if k := s.cache.get(board); k != nil {
				return k, nil
			}
			ctx, cancel := context.WithTimeout(loadCtx, loadTimeout)
			defer cancel()
			return s.load(ctx, board, create)
		})
		var r singleflight.Result
		select {
		case <-ctx.Done():
			return ctx.Err()
		case r = <-result:
		}
		if r.Err != nil {
			return r.Err
		}
		if r.Val.(*cachedKey).use(fn) {
			return nil
		}
		// evicted before it could be used: load it again
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return fmt.Errorf("the key of board %s was evicted %d times before it could be used", board, maxKeyAttempts)
}

// load reads the key of the board from the database, unwraps it and caches it. With create, a missing key is
// created and stored; when another writer stored its key first, that key is used.
func (s *Service) load(ctx context.Context, board uuid.UUID, create bool) (*cachedKey, error) {
	stored, err := s.db.GetBoardKey(ctx, board)
	if errors.Is(err, sql.ErrNoRows) {
		if !create {
			return nil, ErrBoardKeyMissing
		}
		return s.create(ctx, board)
	}
	if err != nil {
		return nil, fmt.Errorf("unable to read the key of board %s: %w", board, err)
	}
	return s.unwrap(ctx, stored)
}

func (s *Service) create(ctx context.Context, board uuid.UUID) (*cachedKey, error) {
	dek, err := s.newDataKey()
	if err != nil {
		return nil, fmt.Errorf("unable to create a board key: %w", err)
	}
	wrapped, err := s.wrapper.Wrap(ctx, board, newDEKVersion, dek)
	if err != nil {
		contentcrypto.Zero(dek)
		return nil, fmt.Errorf("unable to wrap the key of board %s: %w", board, err)
	}
	stored, err := s.db.InsertBoardKey(ctx, DatabaseBoardKey{
		Board:      board,
		KEKVersion: wrapped.KEKVersion,
		DEKVersion: wrapped.DEKVersion,
		WrappedKey: wrapped.Ciphertext,
	})
	if err != nil {
		contentcrypto.Zero(dek)
		return nil, fmt.Errorf("unable to store the key of board %s: %w", board, err)
	}
	if stored.KEKVersion == wrapped.KEKVersion && stored.DEKVersion == wrapped.DEKVersion && bytes.Equal(stored.WrappedKey, wrapped.Ciphertext) {
		return s.cache.put(board, dek, wrapped.DEKVersion), nil
	}
	// another writer stored the key of the board first
	contentcrypto.Zero(dek)
	return s.unwrap(ctx, stored)
}

func (s *Service) unwrap(ctx context.Context, stored DatabaseBoardKey) (*cachedKey, error) {
	dek, err := s.wrapper.Unwrap(ctx, stored.Board, contentcrypto.WrappedKey{
		KEKVersion: stored.KEKVersion,
		DEKVersion: stored.DEKVersion,
		Ciphertext: stored.WrappedKey,
	})
	if err != nil {
		decryptFailuresCounter.Add(ctx, 1)
		return nil, fmt.Errorf("unable to unwrap the key of board %s: %w", stored.Board, err)
	}
	return s.cache.put(stored.Board, dek, stored.DEKVersion), nil
}

// ForgetBoard removes the key of the board from the cache and overwrites it with zeros.
func (s *Service) ForgetBoard(boardID uuid.UUID) {
	s.flights.Forget("r" + boardID.String())
	s.flights.Forget("w" + boardID.String())
	s.cache.forget(boardID)
}

// Close stops the heartbeat and waits for it, overwrites all cached keys with zeros and closes the keyring.
// It is safe to call more than once.
func (s *Service) Close() {
	s.closeOnce.Do(func() {
		s.stopHeartbeat()
		<-s.heartbeatDone

		s.life.Lock()
		defer s.life.Unlock()
		s.closed = true
		s.cache.clear()
		if s.ring != nil {
			s.ring.Close()
		}
	})
}
