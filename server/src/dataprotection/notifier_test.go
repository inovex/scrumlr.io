package dataprotection

import (
	"context"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/revocation"
	"scrumlr.io/server/sessions"
)

// the revocation publisher is the revoker of the service
var _ Revoker = revocation.Publisher(nil)

type notifierFixture struct {
	client   *realtime.MockClient
	notes    *notes.MockNotesService
	sessions *sessions.MockSessionService
	notifier Notifier
	sent     []realtime.BoardEvent
}

func newNotifierFixture(t *testing.T) *notifierFixture {
	f := &notifierFixture{
		client:   realtime.NewMockClient(t),
		notes:    notes.NewMockNotesService(t),
		sessions: sessions.NewMockSessionService(t),
	}
	f.notifier = NewNotifier(&realtime.Broker{Con: f.client}, f.notes, f.sessions)
	return f
}

func (f *notifierFixture) expectPublish(board uuid.UUID) {
	f.client.EXPECT().Publish(mock.Anything, "board."+board.String(), mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, event any) error {
			switch e := event.(type) {
			case realtime.BoardEvent:
				f.sent = append(f.sent, e)
			case *realtime.BoardEvent:
				f.sent = append(f.sent, *e)
			}
			return nil
		}).Maybe()
}

func (f *notifierFixture) types() []realtime.BoardEventType {
	types := []realtime.BoardEventType{}
	for _, event := range f.sent {
		types = append(types, event.Type)
	}
	return types
}

func TestNotifier_BoardDeletedSendsBoardDeleted(t *testing.T) {
	f := newNotifierFixture(t)
	board := uuid.New()
	f.expectPublish(board)

	err := f.notifier.BoardDeleted(context.Background(), board)

	require.NoError(t, err)
	assert.Equal(t, []realtime.BoardEventType{realtime.BoardEventBoardDeleted}, f.types())
}

func TestNotifier_BoardContentsChangedSyncsNotesThenParticipants(t *testing.T) {
	f := newNotifierFixture(t)
	board := uuid.New()
	boardNotes := []*notes.Note{{ID: uuid.New(), Author: uuid.New(), Text: "kept"}}
	boardSessions := []*sessions.BoardSession{{UserID: uuid.New()}}
	f.notes.EXPECT().GetAll(mock.Anything, board).Return(boardNotes, nil).Once()
	f.sessions.EXPECT().GetAll(mock.Anything, board, sessions.BoardSessionFilter{}).Return(boardSessions, nil).Once()
	f.expectPublish(board)

	err := f.notifier.BoardContentsChanged(context.Background(), board)

	require.NoError(t, err)
	require.Equal(t, []realtime.BoardEventType{realtime.BoardEventNotesSync, realtime.BoardEventParticipantsUpdated}, f.types())
	assert.Equal(t, boardNotes, f.sent[0].Data, "all notes of the board, filtered per client by the event filter")
	assert.Equal(t, boardSessions, f.sent[1].Data)
}

func TestNotifier_BoardContentsChangedStillSendsParticipantsWhenNotesFail(t *testing.T) {
	f := newNotifierFixture(t)
	board := uuid.New()
	f.notes.EXPECT().GetAll(mock.Anything, board).Return(nil, errBroken).Once()
	f.sessions.EXPECT().GetAll(mock.Anything, board, sessions.BoardSessionFilter{}).Return([]*sessions.BoardSession{}, nil).Once()
	f.expectPublish(board)

	err := f.notifier.BoardContentsChanged(context.Background(), board)

	assert.ErrorIs(t, err, errBroken)
	assert.Equal(t, []realtime.BoardEventType{realtime.BoardEventParticipantsUpdated}, f.types(),
		"other participants still see the deleted user disappear")
}

func TestNotifier_ParticipantsChangedSendsAllSessions(t *testing.T) {
	f := newNotifierFixture(t)
	board := uuid.New()
	boardSessions := []*sessions.BoardSession{{UserID: uuid.New()}, {UserID: uuid.New()}}
	f.sessions.EXPECT().GetAll(mock.Anything, board, sessions.BoardSessionFilter{}).Return(boardSessions, nil).Once()
	f.expectPublish(board)

	err := f.notifier.ParticipantsChanged(context.Background(), board)

	require.NoError(t, err)
	require.Equal(t, []realtime.BoardEventType{realtime.BoardEventParticipantsUpdated}, f.types())
	assert.Equal(t, boardSessions, f.sent[0].Data)
}

func TestNotifier_ReturnsFailuresOfTheBroker(t *testing.T) {
	f := newNotifierFixture(t)
	board := uuid.New()
	f.client.EXPECT().Publish(mock.Anything, "board."+board.String(), mock.Anything).Return(errBroken).Once()

	err := f.notifier.BoardDeleted(context.Background(), board)

	assert.ErrorIs(t, err, errBroken)
}
