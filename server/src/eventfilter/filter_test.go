package eventfilter

import (
	"errors"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/common"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/role"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/votings"
)

func TestFilterNoFilter(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventColumnsUpdated,
		Data: boardId,
	}

	filterRules := []FilterRule{}

	filter := NewEventFilter(filterRules...)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.Equal(t, event, filteredEvent)
}

func TestFilterColumnUpdatedEventOwnerSession(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventColumnsUpdated,
		Data: []columns.Column{
			{ID: uuid.New(), Color: common.ColorBacklogBlue, Visible: true},
			{ID: uuid.New(), Color: common.ColorGoalGreen, Visible: false},
		},
	}

	mockBoardService := boards.NewMockBoardService(t)

	mockSessionService := sessions.NewMockSessionService(t)
	mockSessionService.EXPECT().GetAll(mock.Anything, boardId, sessions.BoardSessionFilter{}).
		Return([]*sessions.BoardSession{&sessions.BoardSession{UserID: userId, Board: boardId, Role: role.OwnerRole}}, nil)

	mockColumnService := columns.NewMockColumnService(t)

	columnFilter := NewColumnRuleFilter(mockSessionService)
	noteFilter := NewNoteRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	votingFilter := NewVotingRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	voteFilter := NewVoteRuleFilter()

	filter := NewEventFilter(columnFilter, noteFilter, votingFilter, voteFilter)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.NotNil(t, filteredEvent)

	filteredColumns, err := columns.UnmarshallColumnData(filteredEvent.Data)
	assert.NoError(t, err)
	assert.Len(t, filteredColumns, 2)
}

func TestFilterNotesUpdatedEventOwnerSession(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventNotesUpdated,
		Data: []notes.Note{
			{ID: uuid.New(), Author: userId, Text: "Test Note 1", Edited: false, Position: notes.NotePosition{Column: uuid.New()}},
			{ID: uuid.New(), Author: uuid.New(), Text: "Test Note 2", Edited: false, Position: notes.NotePosition{Column: uuid.New()}},
			{ID: uuid.New(), Author: uuid.New(), Text: "Test Note 3", Edited: false, Position: notes.NotePosition{Column: uuid.New()}},
		},
	}

	mockBoardService := boards.NewMockBoardService(t)

	mockSessionService := sessions.NewMockSessionService(t)
	mockSessionService.EXPECT().GetAll(mock.Anything, boardId, sessions.BoardSessionFilter{}).
		Return([]*sessions.BoardSession{&sessions.BoardSession{UserID: userId, Board: boardId, Role: role.OwnerRole}}, nil)

	mockColumnService := columns.NewMockColumnService(t)

	columnFilter := NewColumnRuleFilter(mockSessionService)
	noteFilter := NewNoteRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	votingFilter := NewVotingRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	voteFilter := NewVoteRuleFilter()

	filter := NewEventFilter(columnFilter, noteFilter, votingFilter, voteFilter)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.NotNil(t, filteredEvent)

	filteredNotes, err := technical_helper.UnmarshalSlice[notes.Note](filteredEvent.Data)
	assert.NoError(t, err)
	assert.Len(t, filteredNotes, 3)
}

func TestFilterVotingUpdatedEventOwnerSession(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()

	visibleColumnId := uuid.New()
	columnId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventVotingUpdated,
		Data: votings.VotingUpdated{
			Voting: &votings.Voting{
				ID:                 uuid.New(),
				VoteLimit:          3,
				AllowMultipleVotes: true,
				ShowVotesOfOthers:  false,
				Status:             votings.Closed,
				IsAnonymous:        false,
			},
			Notes: []votings.Note{
				{ID: uuid.New(), Author: uuid.New(), Text: "Test note 1", Edited: false, Position: votings.NotePosition{Column: visibleColumnId}},
				{ID: uuid.New(), Author: userId, Text: "Test note 2", Edited: false, Position: votings.NotePosition{Column: visibleColumnId}},
				{ID: uuid.New(), Author: uuid.New(), Text: "Test note 3", Edited: false, Position: votings.NotePosition{Column: columnId}},
			},
		},
	}

	mockBoardService := boards.NewMockBoardService(t)

	mockSessionService := sessions.NewMockSessionService(t)
	mockSessionService.EXPECT().GetAll(mock.Anything, boardId, sessions.BoardSessionFilter{}).
		Return([]*sessions.BoardSession{&sessions.BoardSession{UserID: userId, Board: boardId, Role: role.OwnerRole}}, nil)

	mockColumnService := columns.NewMockColumnService(t)

	columnFilter := NewColumnRuleFilter(mockSessionService)
	noteFilter := NewNoteRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	votingFilter := NewVotingRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	voteFilter := NewVoteRuleFilter()

	filter := NewEventFilter(columnFilter, noteFilter, votingFilter, voteFilter)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.NotNil(t, filteredEvent)

	filteredVoting, err := votings.UnmarshallVoteData(filteredEvent.Data)
	assert.NoError(t, err)
	assert.Len(t, filteredVoting.Notes, 3)
}

func TestFilterVotesDeletedEvent(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()
	votingId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventVotesDeleted,
		Data: []votings.Vote{
			{Voting: votingId, Note: uuid.New(), User: userId},
			{Voting: votingId, Note: uuid.New(), User: uuid.New()},
			{Voting: votingId, Note: uuid.New(), User: userId},
			{Voting: votingId, Note: uuid.New(), User: uuid.New()},
			{Voting: votingId, Note: uuid.New(), User: userId},
			{Voting: votingId, Note: uuid.New(), User: uuid.New()},
		},
	}

	mockBoardService := boards.NewMockBoardService(t)
	mockSessionService := sessions.NewMockSessionService(t)
	mockColumnService := columns.NewMockColumnService(t)

	columnFilter := NewColumnRuleFilter(mockSessionService)
	noteFilter := NewNoteRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	votingFilter := NewVotingRuleFilter(mockBoardService, mockColumnService, mockSessionService)
	voteFilter := NewVoteRuleFilter()

	filter := NewEventFilter(columnFilter, noteFilter, votingFilter, voteFilter)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.NotNil(t, filteredEvent)

	filteredVotes, err := technical_helper.UnmarshalSlice[votings.Vote](filteredEvent.Data)
	assert.NoError(t, err)
	assert.Len(t, filteredVotes, 3)
}

func TestFilterRuleError(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	userId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventBoardDeleted,
		Data: uuid.New(),
	}

	mockFilterRule := NewMockFilterRule(t)
	mockFilterRule.EXPECT().Supports(mock.Anything, realtime.BoardEventBoardDeleted).
		Return(true)
	mockFilterRule.EXPECT().Prepare(mock.Anything, event, boardId).
		Return(func(uuid.UUID) (*realtime.BoardEvent, error) {
			return nil, errors.New("service error")
		})

	filter := NewEventFilter(mockFilterRule)

	filteredEvent := filter.Prepare(ctx, event, boardId)(userId)

	assert.Nil(t, filteredEvent)
}

func TestFilterLoadsDataOncePerEvent(t *testing.T) {
	ctx := t.Context()
	boardId := uuid.New()
	ownerId := uuid.New()
	firstParticipantId := uuid.New()
	secondParticipantId := uuid.New()

	visibleColumnId := uuid.New()
	hiddenColumnId := uuid.New()

	event := &realtime.BoardEvent{
		Type: realtime.BoardEventNotesUpdated,
		Data: []notes.Note{
			{ID: uuid.New(), Author: firstParticipantId, Text: "first", Position: notes.NotePosition{Column: visibleColumnId}},
			{ID: uuid.New(), Author: secondParticipantId, Text: "second", Position: notes.NotePosition{Column: visibleColumnId}},
			{ID: uuid.New(), Author: ownerId, Text: "hidden", Position: notes.NotePosition{Column: hiddenColumnId}},
		},
	}

	// every service is only called once, independent of the number of users
	mockSessionService := sessions.NewMockSessionService(t)
	mockSessionService.EXPECT().GetAll(mock.Anything, boardId, sessions.BoardSessionFilter{}).
		Return([]*sessions.BoardSession{
			{UserID: ownerId, Board: boardId, Role: role.OwnerRole},
			{UserID: firstParticipantId, Board: boardId, Role: role.ParticipantRole},
			{UserID: secondParticipantId, Board: boardId, Role: role.ParticipantRole},
		}, nil).
		Once()

	mockColumnService := columns.NewMockColumnService(t)
	mockColumnService.EXPECT().GetAll(mock.Anything, boardId).
		Return([]*columns.Column{
			{ID: visibleColumnId, Visible: true},
			{ID: hiddenColumnId, Visible: false},
		}, nil).
		Once()

	mockBoardService := boards.NewMockBoardService(t)
	mockBoardService.EXPECT().Get(mock.Anything, boardId).
		Return(&boards.Board{ID: boardId, ShowNotesOfOtherUsers: true, ShowAuthors: false}, nil).
		Once()

	filter := NewEventFilter(NewNoteRuleFilter(mockBoardService, mockColumnService, mockSessionService))

	userFilter := filter.Prepare(ctx, event, boardId)

	ownerEvent := userFilter(ownerId)
	assert.Equal(t, event, ownerEvent)

	// the notes filtered for one user must not affect the notes of another user
	for _, userId := range []uuid.UUID{firstParticipantId, secondParticipantId, firstParticipantId} {
		filteredEvent := userFilter(userId)
		assert.NotNil(t, filteredEvent)

		filteredNotes, err := notes.UnmarshallNoteData(filteredEvent.Data)
		assert.NoError(t, err)
		assert.Len(t, filteredNotes, 2)

		for _, note := range filteredNotes {
			if note.Text == map[uuid.UUID]string{firstParticipantId: "first", secondParticipantId: "second"}[userId] {
				assert.Equal(t, userId, note.Author)
			} else {
				assert.Equal(t, uuid.Nil(), note.Author)
			}
		}
	}

	assert.Nil(t, userFilter(uuid.New()))
}
