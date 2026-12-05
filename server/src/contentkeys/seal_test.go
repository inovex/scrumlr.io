package contentkeys

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

const noteText = contentcrypto.FieldNoteText

func TestSeal_RoundtripCreatesTheBoardKeyLazilyWithTheActiveKeyVersion(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, store := newFakeDB(t, ModeOn)
	s := startService(t, context.Background(), onConfig(keys, 2), db, permissiveAudit(t), options{})
	board, note := uuid.New(), uuid.New()
	require.Zero(t, store.boardKeyCount(), "starting creates no board key")

	sealed, err := s.Seal(context.Background(), noteText, board, note, "Retro: mehr Pausen 🧘")
	require.NoError(t, err)
	opened, err := s.Open(context.Background(), noteText, board, note, sealed)

	require.NoError(t, err)
	assert.Equal(t, "Retro: mehr Pausen 🧘", opened)
	stored, ok := store.boardKey(board)
	require.True(t, ok)
	assert.Equal(t, board, stored.Board)
	assert.Equal(t, uint32(2), stored.KEKVersion, "new board keys are wrapped with the active key version")
	assert.Equal(t, uint32(1), stored.DEKVersion)
	assert.NotEmpty(t, stored.WrappedKey)
	dekVersion, err := contentcrypto.DataKeyVersion(sealed)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), dekVersion)
}

func TestSeal_ReusesTheKeyOfTheBoard(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	board := uuid.New()

	_, err := s.Seal(context.Background(), noteText, board, uuid.New(), "first")
	require.NoError(t, err)
	_, err = s.Seal(context.Background(), noteText, board, uuid.New(), "second")
	require.NoError(t, err)

	assert.Equal(t, int64(1), store.insertBoardKeyCalls.Load())
	assert.Equal(t, 1, store.boardKeyCount())
}

func TestSeal_ValuesOpenInAnotherReplicaInModeDecrypt(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	writer := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	board, note := uuid.New(), uuid.New()
	sealed, err := writer.Seal(context.Background(), noteText, board, note, "persisted key")
	require.NoError(t, err)

	reader := startService(t, context.Background(), decryptConfig(keys, 1), db, permissiveAudit(t), options{})
	opened, err := reader.Open(context.Background(), noteText, board, note, sealed)

	require.NoError(t, err)
	assert.Equal(t, "persisted key", opened)
}

func TestSeal_ParallelSealsOfOneBoardCreateExactlyOneKey(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.getBoardKeyDelay = 5 * time.Millisecond // let all callers overlap while the key is loaded
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	board := uuid.New()

	const writers = 50
	notes := make([]uuid.UUID, writers)
	sealed := make([][]byte, writers)
	errs := make([]error, writers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range writers {
		notes[i] = uuid.New()
		wg.Go(func() {
			<-start
			sealed[i], errs[i] = s.Seal(context.Background(), noteText, board, notes[i], fmt.Sprintf("note %d", i))
		})
	}
	close(start)
	wg.Wait()

	assert.Equal(t, int64(1), store.insertBoardKeyCalls.Load(), "one process creates the key of a board only once")
	assert.Equal(t, 1, store.boardKeyCount())
	// every value opens with the stored key, in a replica that never saw the key being created
	reader := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	for i := range writers {
		require.NoError(t, errs[i])
		opened, err := reader.Open(context.Background(), noteText, board, notes[i], sealed[i])
		require.NoError(t, err)
		assert.Equal(t, fmt.Sprintf("note %d", i), opened)
	}
}

func TestSeal_CancelledFirstCallerDoesNotFailOthersLoadingTheSameKey(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.getBoardKeyDelay = 200 * time.Millisecond
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	board, note := uuid.New(), uuid.New()

	first, cancel := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		_, err := s.Seal(first, noteText, board, uuid.New(), "cancelled")
		firstErr <- err
	}()
	require.Eventually(t, func() bool { return store.getBoardKeyCalls.Load() == 1 }, 2*time.Second, time.Millisecond)

	secondDone := make(chan struct{})
	var sealed []byte
	var secondErr error
	go func() {
		defer close(secondDone)
		sealed, secondErr = s.Seal(context.Background(), noteText, board, note, "still sealed")
	}()
	time.Sleep(20 * time.Millisecond) // let the second caller wait for the same load
	cancel()

	select {
	case err := <-firstErr:
		assert.ErrorIs(t, err, context.Canceled, "the cancelled caller returns at once")
	case <-time.After(100 * time.Millisecond):
		t.Fatal("the cancelled caller keeps waiting for the load")
	}
	<-secondDone
	require.NoError(t, secondErr, "the cancellation of one caller does not fail the shared load")
	opened, err := s.Open(context.Background(), noteText, board, note, sealed)
	require.NoError(t, err)
	assert.Equal(t, "still sealed", opened)
	assert.Equal(t, 1, store.boardKeyCount())
}

func TestSeal_UsesTheKeyOfAConcurrentWriterThatStoredItFirst(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	spy := &keySpy{}
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), spy.options(nil))
	board, note := uuid.New(), uuid.New()
	// another replica inserts its key between our read and our insert: ON CONFLICT keeps the other key
	store.insertBoardKeyHook = func(DatabaseBoardKey) (DatabaseBoardKey, error) {
		store.addForeignBoardKey(t, keys, 1, board)
		winner, _ := store.boardKey(board)
		return winner, nil
	}

	sealed, err := s.Seal(context.Background(), noteText, board, note, "winner key")
	require.NoError(t, err)

	store.insertBoardKeyHook = nil
	reader := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	opened, err := reader.Open(context.Background(), noteText, board, note, sealed)
	require.NoError(t, err, "the value must be sealed with the stored key, not with the discarded one")
	assert.Equal(t, "winner key", opened)
	created := spy.createdKeys()
	require.Len(t, created, 1)
	assert.True(t, isZero(created[0]), "the discarded own key is overwritten with zeros")
}

func TestSeal_IsOnlyAllowedInModeOn(t *testing.T) {
	keys := newTestKeys(t, 1)
	tests := []struct {
		mode Mode
		cfg  Config
	}{
		{ModeOff, Config{Mode: ModeOff, Keys: keys.list}},
		{ModeDecrypt, decryptConfig(keys, 1)},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode), func(t *testing.T) {
			db, store := newFakeDB(t, tt.mode)
			s := startService(t, context.Background(), tt.cfg, db, permissiveAudit(t), options{})

			sealed, err := s.Seal(context.Background(), noteText, uuid.New(), uuid.New(), "plaintext")

			assert.ErrorIs(t, err, ErrNotWriting)
			assert.Nil(t, sealed)
			assert.Zero(t, store.boardKeyCount(), "no board key is created outside mode on")
		})
	}
}

func TestSeal_RejectsEmptyText(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})

	sealed, err := s.Seal(context.Background(), noteText, uuid.New(), uuid.New(), "")

	assert.ErrorIs(t, err, contentcrypto.ErrEmptyPlaintext)
	assert.Nil(t, sealed)
}

func TestOpen_InModeOffFails(t *testing.T) {
	db, _ := newFakeDB(t, ModeOff)
	s := startService(t, context.Background(), Config{Mode: ModeOff}, db, permissiveAudit(t), options{})

	opened, err := s.Open(context.Background(), noteText, uuid.New(), uuid.New(), []byte{1, 0, 0, 0, 1})

	assert.ErrorIs(t, err, ErrEncryptionOff)
	assert.Empty(t, opened)
}

func TestOpen_WithoutBoardKeyFailsAndCreatesNone(t *testing.T) {
	keys := newTestKeys(t, 1)
	for _, mode := range []Mode{ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, mode)
			s := startService(t, context.Background(), configFor(keys, mode), db, permissiveAudit(t), options{})

			opened, err := s.Open(context.Background(), noteText, uuid.New(), uuid.New(), []byte{1, 0, 0, 0, 1, 2, 3})

			assert.ErrorIs(t, err, ErrBoardKeyMissing)
			assert.Empty(t, opened)
			assert.Zero(t, store.insertBoardKeyCalls.Load(), "reading never creates a board key")
		})
	}
}

func TestOpen_FailuresAreErrorsNeverEmptyTextAndAreCounted(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	board, otherBoard, note := uuid.New(), uuid.New(), uuid.New()
	sealed, err := s.Seal(context.Background(), noteText, board, note, "secret")
	require.NoError(t, err)
	_, err = s.Seal(context.Background(), noteText, otherBoard, uuid.New(), "other board has a key too")
	require.NoError(t, err)

	flipped := append([]byte(nil), sealed...)
	flipped[len(flipped)-1] ^= 0x01

	tests := []struct {
		name   string
		field  contentcrypto.Field
		board  uuid.UUID
		record uuid.UUID
		sealed []byte
	}{
		{"value of another board", noteText, otherBoard, note, sealed},
		{"value of another record", noteText, board, uuid.New(), sealed},
		{"value of another field", contentcrypto.FieldBoardName, board, note, sealed},
		{"manipulated value", noteText, board, note, flipped},
		{"truncated value", noteText, board, note, sealed[:8]},
		{"garbage", noteText, board, note, []byte("plain text, not sealed")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := counterValue(t, metricDecryptFailures)

			opened, err := s.Open(context.Background(), tt.field, tt.board, tt.record, tt.sealed)

			assert.Error(t, err)
			assert.Empty(t, opened)
			assert.Equal(t, before+1, counterValue(t, metricDecryptFailures), "every decryption failure is counted")
		})
	}
}

func TestOpen_FailsWhenTheBoardKeyCannotBeUnwrapped(t *testing.T) {
	keys := newTestKeys(t, 1)
	other := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeDecrypt)
	board := uuid.New()
	// a board key of version 1 wrapped with a different key of version 1 (no check value was stored before)
	store.addForeignBoardKey(t, other, 1, board)
	s := startService(t, context.Background(), decryptConfig(keys, 1), db, permissiveAudit(t), options{})
	before := counterValue(t, metricDecryptFailures)

	opened, err := s.Open(context.Background(), noteText, board, uuid.New(), []byte{1, 0, 0, 0, 1, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})

	assert.Error(t, err)
	assert.Empty(t, opened)
	assert.Equal(t, before+1, counterValue(t, metricDecryptFailures))
}

func TestSealAndOpen_FailAfterClose(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	s, err := start(context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	require.NoError(t, err)
	board, note := uuid.New(), uuid.New()
	sealed, err := s.Seal(context.Background(), noteText, board, note, "before close")
	require.NoError(t, err)

	s.Close()

	_, err = s.Seal(context.Background(), noteText, board, uuid.New(), "after close")
	assert.ErrorIs(t, err, ErrClosed)
	opened, err := s.Open(context.Background(), noteText, board, note, sealed)
	assert.ErrorIs(t, err, ErrClosed)
	assert.Empty(t, opened)
}

func TestClose_OverwritesAllKeysAndClosesTheKeyring(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	spy := &keySpy{}
	s, err := start(context.Background(), onConfig(keys, 1), db, permissiveAudit(t), spy.options(nil))
	require.NoError(t, err)
	created, existing := uuid.New(), uuid.New()
	_, err = s.Seal(context.Background(), noteText, created, uuid.New(), "new board key")
	require.NoError(t, err)
	// a key that was created by another replica is unwrapped
	reader, err := start(context.Background(), onConfig(keys, 1), db, permissiveAudit(t), spy.options(nil))
	require.NoError(t, err)
	t.Cleanup(reader.Close)
	_, err = reader.Seal(context.Background(), noteText, existing, uuid.New(), "other")
	require.NoError(t, err)
	_, err = s.Seal(context.Background(), noteText, existing, uuid.New(), "unwrapped board key")
	require.NoError(t, err)
	require.GreaterOrEqual(t, spy.unwrapCount(), 1)

	s.Close()

	assert.True(t, isZero(spy.createdKeys()[0]), "a created key is overwritten on Close")
	assert.True(t, isZero(spy.unwrapped(0)), "an unwrapped key is overwritten on Close")
	require.NotEmpty(t, spy.keyrings)
	assert.False(t, spy.keyrings[0].Has(1), "the keyring is closed")
}
