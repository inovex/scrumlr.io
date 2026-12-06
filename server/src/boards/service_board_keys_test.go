package boards

import (
	"context"
	"errors"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/realtime"
)

// newBoardServiceForDeletion wires only what deleting a board needs; every other dependency is unused.
func newBoardServiceForDeletion(t *testing.T) (BoardService, *MockBoardDatabase, *MockBoardKeyForgetter, *realtime.MockClient) {
	t.Helper()
	database := NewMockBoardDatabase(t)
	keys := NewMockBoardKeyForgetter(t)
	client := realtime.NewMockClient(t)
	broker := &realtime.Broker{Con: client}
	service := NewBoardService(database, broker, nil, nil, nil, nil, nil, nil, nil, nil, nil, newStaticSettings(instancesettings.Defaults()), keys)
	return service, database, keys, client
}

func TestDelete_ForgetsTheContentKeyOfTheDeletedBoard(t *testing.T) {
	service, database, keys, client := newBoardServiceForDeletion(t)
	boardID := uuid.New()
	deleted := false
	database.EXPECT().DeleteBoard(mock.Anything, boardID).RunAndReturn(func(context.Context, uuid.UUID) error {
		deleted = true
		return nil
	})
	client.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	keys.EXPECT().ForgetBoard(boardID).Run(func(uuid.UUID) {
		assert.True(t, deleted, "the key is forgotten after the board was deleted")
	}).Once()

	err := service.Delete(context.Background(), boardID)

	assert.NoError(t, err)
}

func TestDelete_KeepsTheContentKeyWhenTheDeletionFails(t *testing.T) {
	service, database, keys, _ := newBoardServiceForDeletion(t)
	boardID := uuid.New()
	database.EXPECT().DeleteBoard(mock.Anything, boardID).Return(errors.New("database down"))

	err := service.Delete(context.Background(), boardID)

	assert.Error(t, err)
	keys.AssertNotCalled(t, "ForgetBoard", mock.Anything)
}
