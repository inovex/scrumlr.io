package boards

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"uuid"

	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/role"
	"scrumlr.io/server/sessionrequests"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/users"

	"scrumlr.io/server/columns"
	"scrumlr.io/server/common"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/votings"
)

const getBoardFailureMessage = "failed to get board"
const getColumnsFailureMessage = "failed to get columns"
const getNotesFailureMessage = "failed to get notes"
const byPassphrasePolicyMessage = "passphrase should not be set for policies except 'BY_PASSPHRASE'"
const boardTimerUpdateFailureMessage = "failed to update board timer"

type Service struct {
	clock                    timeprovider.TimeProvider
	passwordEncoder          encoder.PasswordEncoder
	database                 BoardDatabase
	realtime                 *realtime.Broker
	boardLastModifiedUpdater BoardLastModifiedUpdater

	columnService         columns.ColumnService
	notesService          notes.NotesService
	sessionService        sessions.SessionService
	sessionRequestService sessionrequests.SessionRequestService
	reactionService       reactions.ReactionService
	votingService         votings.VotingService
	userService           users.UserService

	settings instancesettings.Reader
	keys     BoardKeyForgetter
}

// BoardKeyForgetter drops the cached content key of a deleted board (*contentkeys.Service).
type BoardKeyForgetter interface {
	ForgetBoard(boardID uuid.UUID)
}

type LastModifiedUpdater struct {
	database BoardDatabase
	clock    timeprovider.TimeProvider
}

type BoardDatabase interface {
	CreateBoard(ctx context.Context, board DatabaseBoardInsert) (DatabaseBoard, error)
	UpdateBoard(ctx context.Context, update DatabaseBoardUpdate) (DatabaseBoard, error)
	UpdateBoardTimer(ctx context.Context, update DatabaseBoardTimerUpdate) (DatabaseBoard, error)
	UpdateBoardPassphrase(ctx context.Context, update DatabaseBoardPassphraseUpdate) (DatabaseBoard, error)
	GetBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error)
	DeleteBoard(ctx context.Context, id uuid.UUID) error
	GetBoards(ctx context.Context, userID uuid.UUID) ([]DatabaseBoard, error)
}

type BoardLastModifiedUpdater interface {
	UpdateLastModified(ctx context.Context, boardID uuid.UUID, time time.Time) error
}

func NewBoardService(
	db BoardDatabase,
	rt *realtime.Broker,
	sessionService sessions.SessionService,
	sessionRequestService sessionrequests.SessionRequestService,
	columnService columns.ColumnService,
	noteService notes.NotesService,
	reactionService reactions.ReactionService,
	votingService votings.VotingService,
	userService users.UserService,
	clock timeprovider.TimeProvider,
	passwordEncoder encoder.PasswordEncoder,
	settings instancesettings.Reader,
	keys BoardKeyForgetter,
) BoardService {
	b := new(Service)
	b.clock = clock
	b.passwordEncoder = passwordEncoder
	b.database = db
	b.realtime = rt
	b.sessionService = sessionService
	b.sessionRequestService = sessionRequestService
	b.columnService = columnService
	b.notesService = noteService
	b.reactionService = reactionService
	b.votingService = votingService
	b.userService = userService
	b.settings = settings
	b.keys = keys
	b.boardLastModifiedUpdater = NewLastModifiedUpdater(db, clock)

	return b
}

func (service *Service) Create(ctx context.Context, body CreateBoardRequest) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.create")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.create.user", body.Owner.String()),
		attribute.String("scrumlr.boards.service.create.access_policy", string(body.AccessPolicy)),
		attribute.Int("scrumlr.boards.service.create.columns.count", len(body.Columns)),
	)

	board, err := service.mapCreateBoardInsert(ctx, body)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("invalid board create request"))
		return nil, err
	}

	// create the board
	b, err := service.database.CreateBoard(ctx, board)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create board"))
		log.Errorw("unable to create board", "owner", body.Owner, "policy", body.AccessPolicy, "error", err)
		return nil, CreateBoardError(Internal, "unable to create board for owner", err)
	}

	_, err = service.createColumnsOnBoard(ctx, b.ID, body.Owner, body.Columns)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create column"))
		return nil, err
	}

	// create the owner session
	sessionRequest := sessions.BoardSessionCreateRequest{Board: b.ID, User: body.Owner, Role: role.OwnerRole}
	_, err = service.sessionService.Create(ctx, sessionRequest)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create session"))
		return nil, err
	}

	boardCreatedCounter.Add(ctx, 1)
	return new(Board).From(b), nil
}

func (service *Service) Import(ctx context.Context, owner uuid.UUID, request ImportBoardRequest) (*ImportBoardResponse, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.import")
	defer span.End()

	board, columnMap, err := service.createImportedBoard(ctx, owner, request)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to import board"))
		return nil, err
	}

	warnings, err := service.processImportedNotes(ctx, board.ID, request, columnMap)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to import notes or columns"))
		return nil, err
	}

	return &ImportBoardResponse{Board: board, ImportWarnings: warnings}, nil
}

func (service *Service) Join(ctx context.Context, board *Board, user uuid.UUID, request JoinBoardRequest) (bool, string, int, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.join")
	defer span.End()

	sessionExists, err := service.sessionService.Exists(ctx, board.ID, user)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to check session"))
		return false, "", 0, err
	}

	if sessionExists {
		banned, err := service.sessionService.IsParticipantBanned(ctx, board.ID, user)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to check if participant is banned"))
			return false, "", 0, err
		}

		if banned {
			err := errors.New("participant is currently banned from this session")
			otel.RecordErrorSpan(span, err, new("participant is banned"))
			return false, "", 0, CreateBoardError(Forbidden, err.Error(), err)
		}

		return true, fmt.Sprintf("/boards/%s/participants/%s", board.ID, user), http.StatusSeeOther, nil
	}

	if board.AccessPolicy == ByInvite && !service.settings.Current(ctx).AnonymousJoinEnabled {
		// an open request stays answerable, also for anonymous users: they are sent back to it
		requestExists, err := service.sessionRequestService.Exists(ctx, board.ID, user)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to check session requests"))
			return false, "", 0, err
		}
		if requestExists {
			return false, fmt.Sprintf("/boards/%s/requests/%s", board.ID, user), http.StatusSeeOther, nil
		}
	}

	if err := service.checkAnonymousJoin(ctx, user); err != nil {
		otel.RecordErrorSpan(span, err, new("anonymous join not allowed"))
		return false, "", 0, err
	}

	switch board.AccessPolicy {
	case Public:
		return service.joinPublic(ctx, board, user)

	case ByPassphrase:
		return service.joinByPassphrase(ctx, board, user, request)

	case ByInvite:
		return service.joinByInvite(ctx, board, user)

	default:
		err := errors.New("invalid access policy")
		otel.RecordErrorSpan(span, err, new("invalid access policy"))
		return false, "", 0, CreateBoardError(BadRequest, err.Error(), err)
	}
}

func (service *Service) Get(ctx context.Context, id uuid.UUID) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.get")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.get.board", id.String()),
	)

	board, err := service.database.GetBoard(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new("no board found"))
			return nil, CreateBoardError(NotFound, "no board found", err)
		}

		otel.RecordErrorSpan(span, err, new(getBoardFailureMessage))
		log.Errorw("unable to get board", "boardID", id, "err", err)
		return nil, CreateBoardError(Internal, getBoardFailureMessage, err)
	}

	return new(Board).From(board), err
}

// GetBoards get all associated boards of a given user
func (service *Service) GetBoards(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.get.all")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.get.all.user", userID.String()),
	)

	boards, err := service.database.GetBoards(ctx, userID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get boards"))
		log.Errorw("unable to get boards of user", "userID", userID, "err", err)
		return nil, CreateBoardError(Internal, "unable to get boards of user", err)
	}

	result := make([]uuid.UUID, 0, len(boards))
	for _, board := range boards {
		result = append(result, board.ID)
	}

	return result, nil
}

func (service *Service) BoardOverview(ctx context.Context, boardIDs []uuid.UUID, user uuid.UUID) ([]*BoardOverview, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.get.overview")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.get.overview.user", user.String()),
	)

	overviewBoards := make([]*BoardOverview, 0, len(boardIDs))
	for _, id := range boardIDs {
		board, err := service.Get(ctx, id)
		if err != nil {
			otel.RecordErrorSpan(span, err, new(getBoardFailureMessage))
			log.Errorw("unable to get board overview", "board", id, "err", err)
			return nil, err
		}

		boardSessions, err := service.sessionService.GetAll(ctx, id, sessions.BoardSessionFilter{})
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to get sessions"))
			log.Errorw("unable to get board overview", "board", id, "err", err)
			return nil, err
		}

		boardColumns, err := service.columnService.GetAll(ctx, id)
		if err != nil {
			otel.RecordErrorSpan(span, err, new(getColumnsFailureMessage))
			log.Errorw("unable to get board overview", "board", id, "err", err)
			return nil, err
		}

		boardNotes, err := service.notesService.GetAll(ctx, id)
		if err != nil {
			otel.RecordErrorSpan(span, err, new(getNotesFailureMessage))
			log.Errorw("unable to get board overview", "board", id, "err", err)
			return nil, err
		}

		participantNum := len(boardSessions)
		for _, session := range boardSessions {
			// Participants should not be able to see hidden columns and their respective notes.
			if session.UserID == user {
				if !session.Role.CanSeeHiddenColumns() {
					boardColumns = columns.ColumnSlice(boardColumns).FilterVisibleColumns()
					// also filter those notes where their respective column is hidden,
					// at this point boardColumns only contains visible columns.
					boardNotes = technical_helper.Filter(boardNotes, func(note *notes.Note) bool {
						return columns.ColumnSlice(boardColumns).ContainsNote(note)
					})
				}
				overviewBoards = append(overviewBoards, &BoardOverview{
					Board:        board,
					Columns:      boardColumns,
					CreatedAt:    board.CreatedAt,
					Participants: participantNum,
					Role:         session.Role,
					Favourite:    session.Favourite,
					NoteCount:    len(boardNotes),
				})
			}
		}
	}

	return overviewBoards, nil
}

func (service *Service) FullBoard(ctx context.Context, boardID uuid.UUID) (*FullBoard, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.get.full")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.get.full.board", boardID.String()),
	)

	board, err := service.Get(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getBoardFailureMessage))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardSessions, err := service.sessionService.GetAll(ctx, boardID, sessions.BoardSessionFilter{})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get sessions"))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardColumns, err := service.columnService.GetAll(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getColumnsFailureMessage))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardNotes, err := service.notesService.GetAll(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getNotesFailureMessage))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardReactions, err := service.reactionService.GetAll(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get reactions"))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardVotings, err := service.votingService.GetAll(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get votings"))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	boardVotes, err := service.votingService.GetVotes(ctx, boardID, votings.VoteFilter{})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get votes"))
		log.Errorw("unable to get full board", "boardID", boardID, "err", err)
		return nil, err
	}

	return &FullBoard{
		Board:         board,
		BoardSessions: boardSessions,
		Columns:       boardColumns,
		Notes:         boardNotes,
		Reactions:     boardReactions,
		Votings:       boardVotings,
		Votes:         boardVotes,
	}, nil
}

func (service *Service) Export(ctx context.Context, boardID uuid.UUID, accept string) (*ExportBoardResponse, error) {
	fullBoard, err := service.FullBoard(ctx, boardID)
	if err != nil {
		return nil, err
	}

	visibleColumns, visibleNotes := getVisibleData(fullBoard)

	switch accept {
	case "", "*/*", "application/json":
		return &ExportBoardResponse{
			Board:        fullBoard.Board,
			Participants: fullBoard.BoardSessions,
			Columns:      visibleColumns,
			Notes:        visibleNotes,
			Votings:      fullBoard.Votings,
		}, nil
	case "text/csv":
		records, err := service.buildCSVRecords(ctx, fullBoard, visibleColumns, visibleNotes)
		if err != nil {
			return nil, err
		}
		return &ExportBoardResponse{
			CSVRecords: records,
		}, nil
	default:
		return nil, CreateBoardError(BadRequest, fmt.Sprintf("unsupported accept type: %s", accept), nil)
	}
}

func (service *Service) Update(ctx context.Context, body BoardUpdateRequest) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.update")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.update.board", body.ID.String()),
	)

	if body.Name != nil && len(*body.Name) == 0 {
		err := errors.New("name cannot be empty")
		otel.RecordErrorSpan(span, err, nil)
		return nil, CreateBoardError(BadRequest, "name cannot be empty", err)
	}

	update := DatabaseBoardUpdate{
		ID:                    body.ID,
		Name:                  body.Name,
		Description:           body.Description,
		ShowAuthors:           body.ShowAuthors,
		ShowNotesOfOtherUsers: body.ShowNotesOfOtherUsers,
		ShowNoteReactions:     body.ShowNoteReactions,
		AllowStacking:         body.AllowStacking,
		IsLocked:              body.IsLocked,
		TimerStart:            body.TimerStart,
		TimerEnd:              body.TimerEnd,
		SharedNote:            body.SharedNote,
	}

	if body.AccessPolicy != nil {
		if err := service.checkAccessPolicyChange(ctx, body.ID, *body.AccessPolicy); err != nil {
			otel.RecordErrorSpan(span, err, new("access policy not allowed"))
			return nil, err
		}

		update.AccessPolicy = body.AccessPolicy
		switch *body.AccessPolicy {
		case ByInvite, Public:
			if body.Passphrase != nil {
				err := errors.New(byPassphrasePolicyMessage)
				otel.RecordErrorSpan(span, err, nil)
				return nil, CreateBoardError(BadRequest, byPassphrasePolicyMessage, err)
			}
		case ByPassphrase:
			if body.Passphrase == nil || len(*body.Passphrase) == 0 {
				err := errors.New("passphrase must be set if policy 'BY_PASSPHRASE' is selected")
				otel.RecordErrorSpan(span, err, new("no passphrase provided"))
				return nil, CreateBoardError(BadRequest, "passphrase must be set on access policy 'BY_PASSPHRASE'", err)
			}

			passphrase, salt, err := service.passwordEncoder.Encode(*body.Passphrase)
			if err != nil {
				otel.RecordErrorSpan(span, err, new("failed to encode passphrase"))
				log.Error("failed to encode passphrase")
				return nil, CreateBoardError(Internal, "failed to encode passphrase", err)
			}

			update.Passphrase = passphrase
			update.Salt = salt
		}
	}

	board, err := service.database.UpdateBoard(ctx, update)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to update board"))
		log.Errorw("unable to update board", "err", err)
		return nil, CreateBoardError(Internal, "failed to update board", err)
	}

	if err := service.boardLastModifiedUpdater.UpdateLastModified(ctx, board.ID, service.clock.Now()); err != nil {
		log.Warnw("unable to update last modified", "board", board, "err", err)
	}

	service.updatedBoard(ctx, board)

	return new(Board).From(board), err
}

func (service *Service) Delete(ctx context.Context, id uuid.UUID) error {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.delete")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.delete.board", id.String()),
	)

	err := service.database.DeleteBoard(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete board"))
		log.Errorw("unable to delete board", "err", err)
		return CreateBoardError(Internal, "failed to delete board", err)
	}

	if service.keys != nil {
		service.keys.ForgetBoard(id)
	}
	service.deletedBoard(ctx, id)
	boardDeletedCounter.Add(ctx, 1)

	return nil
}

func (service *Service) SetTimer(ctx context.Context, id uuid.UUID, minutes uint8) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.timer.set")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.timer.set.board", id.String()),
		attribute.Int("scrumlr.boards.service.board.timer.set.minutes", int(minutes)),
	)

	timerStart := service.clock.Now().Local()
	timerEnd := timerStart.Add(time.Minute * time.Duration(minutes))
	update := DatabaseBoardTimerUpdate{
		ID:         id,
		TimerStart: &timerStart,
		TimerEnd:   &timerEnd,
	}

	board, err := service.database.UpdateBoardTimer(ctx, update)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(boardTimerUpdateFailureMessage))
		log.Errorw("unable to update board timer", "err", err)
		return nil, CreateBoardError(Internal, boardTimerUpdateFailureMessage, err)
	}

	service.updatedBoardTimer(ctx, board)

	boardTimerSetCounter.Add(ctx, 1)
	return new(Board).From(board), err
}

func (service *Service) IncrementTimer(ctx context.Context, id uuid.UUID) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.timer.increment")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.timer.increment.board", id.String()),
	)

	board, err := service.database.GetBoard(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getBoardFailureMessage))
		log.Errorw("unable to get board", "boardID", id, "err", err)
		return nil, CreateBoardError(Internal, getBoardFailureMessage, err)
	}

	var timerStart time.Time
	var timerEnd time.Time

	currentTime := service.clock.Now().Local()

	if board.TimerEnd.After(currentTime) {
		timerStart = *board.TimerStart
		timerEnd = board.TimerEnd.Add(time.Minute)
	} else {
		timerStart = currentTime
		timerEnd = currentTime.Add(time.Minute)
	}

	update := DatabaseBoardTimerUpdate{
		ID:         board.ID,
		TimerStart: &timerStart,
		TimerEnd:   &timerEnd,
	}

	board, err = service.database.UpdateBoardTimer(ctx, update)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(boardTimerUpdateFailureMessage))
		log.Errorw("unable to update board timer", "err", err)
		return nil, CreateBoardError(Internal, boardTimerUpdateFailureMessage, err)
	}

	service.updatedBoardTimer(ctx, board)

	return new(Board).From(board), nil
}

func (service *Service) DeleteTimer(ctx context.Context, id uuid.UUID) (*Board, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.timer.delete")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.timer.delete.board", id.String()),
	)

	update := DatabaseBoardTimerUpdate{
		ID:         id,
		TimerStart: nil,
		TimerEnd:   nil,
	}

	board, err := service.database.UpdateBoardTimer(ctx, update)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete board timer"))
		log.Errorw("unable to update board timer", "err", err)
		return nil, CreateBoardError(Internal, "failed to delete board timer", err)
	}

	service.updatedBoardTimer(ctx, board)

	boardTimerDeletedCounter.Add(ctx, 1)
	return new(Board).From(board), err
}

// This middleware checks if the user has a moderator session for the board and if the board is locked. If the user is not a moderator and the board is locked, it returns a forbidden error. Otherwise, it adds the board's editability status to the context and calls the next handler.
// NOTE: The BoardEditableContext needs to be outsourced to the API layer -> more refactoring work required

func (service *Service) BoardEditableContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, span := tracer.Start(r.Context(), "scrumlr.boards.service.board.editable")
		defer span.End()
		log := logger.FromContext(ctx)

		board := ctx.Value(identifiers.BoardIdentifier).(uuid.UUID)
		user := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)

		span.SetAttributes(
			attribute.String("scrumlr.sessions.service.context.editable.board", board.String()),
			attribute.String("scrumlr.sessions.service.context.editable.user", user.String()),
		)

		isMod, err := service.sessionService.ModeratorSessionExists(ctx, board, user)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to check session"))
			log.Errorw("unable to verify board session", "err", err)
			common.Throw(w, r, common.InternalServerError)
			return
		}

		settings, err := service.Get(ctx, board)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to get board settings"))
			log.Errorw("unable to verify board settings", "err", err)
			common.Throw(w, r, common.BadRequestError(errors.New("unable to verify board settings")))
			return
		}

		if !isMod && settings.IsLocked {
			otel.RecordErrorSpan(span, err, new("not allowed to edit board"))
			log.Errorw("not allowed to edit board", "err", err)
			common.Throw(w, r, common.ForbiddenError(errors.New("not authorized to change board")))
			return
		}

		boardEditable := context.WithValue(ctx, identifiers.BoardEditableIdentifier, settings.IsLocked)
		next.ServeHTTP(w, r.WithContext(boardEditable))
	})
}

func getVisibleData(board *FullBoard) ([]*columns.Column, []*notes.Note) {
	visibleColumns := make([]*columns.Column, 0, len(board.Columns))
	visibleColIDs := make(map[uuid.UUID]struct{})

	for _, column := range board.Columns {
		if column.Visible {
			visibleColumns = append(visibleColumns, column)
			visibleColIDs[column.ID] = struct{}{}
		}
	}

	visibleNotes := make([]*notes.Note, 0, len(board.Notes))
	for _, note := range board.Notes {
		if _, ok := visibleColIDs[note.Position.Column]; ok {
			visibleNotes = append(visibleNotes, note)
		}
	}

	return visibleColumns, visibleNotes
}

func (service *Service) buildCSVRecords(ctx context.Context, board *FullBoard, cols []*columns.Column, notes []*notes.Note) ([][]string, error) {
	header := []string{"note_id", "author_id", "author", "text", "column_id", "column", "rank", "stack"}

	for index, voting := range board.Votings {
		if voting.Status == votings.Closed {
			header = append(header, fmt.Sprintf("voting_%d", index))
		}
	}

	colNames := make(map[uuid.UUID]string, len(cols))
	for _, c := range cols {
		colNames[c.ID] = c.Name
	}

	validSessionUsers := make(map[uuid.UUID]struct{}, len(board.BoardSessions))
	for _, session := range board.BoardSessions {
		validSessionUsers[session.UserID] = struct{}{}
	}

	userCache := make(map[uuid.UUID]string)
	records := [][]string{header}

	for _, note := range notes {
		stack := "null"
		if note.Position.Stack != nil {
			stack = note.Position.Stack.String()
		}

		colName := note.Position.Column.String()
		if name, ok := colNames[note.Position.Column]; ok {
			colName = name
		}

		authorID := note.Author
		authorName, err := service.resolveAuthorName(ctx, authorID, validSessionUsers, userCache)
		if err != nil {
			return nil, err
		}

		row := []string{
			note.ID.String(),
			authorID.String(),
			authorName,
			note.Text,
			note.Position.Column.String(),
			colName,
			strconv.Itoa(note.Position.Rank),
			stack,
		}

		for _, voting := range board.Votings {
			if voting.Status == votings.Closed {
				votes := "0"
				if voting.VotingResults != nil {
					votes = strconv.Itoa(voting.VotingResults.Votes[note.ID].Total)
				}
				row = append(row, votes)
			}
		}

		records = append(records, row)
	}

	return records, nil
}

func (service *Service) resolveAuthorName(ctx context.Context, authorID uuid.UUID, validSessionUsers map[uuid.UUID]struct{}, userCache map[uuid.UUID]string) (string, error) {
	if _, ok := validSessionUsers[authorID]; ok {
		if cachedName, exists := userCache[authorID]; exists {
			return cachedName, nil
		} else {
			user, err := service.userService.Get(ctx, authorID)
			if err != nil {
				return "", err
			}
			userCache[authorID] = user.Name
			return user.Name, nil
		}
	} else {
		return "unknown user", nil
	}
}

// checkAnonymousJoin rejects anonymous users while joining boards is disabled for them on this instance.
// The user is only loaded when anonymous joining is disabled.
func (service *Service) checkAnonymousJoin(ctx context.Context, userID uuid.UUID) error {
	if service.settings.Current(ctx).AnonymousJoinEnabled {
		return nil
	}

	user, err := service.userService.Get(ctx, userID)
	if err != nil {
		return err
	}

	if user.AccountType == common.Anonymous {
		return CreateBoardError(Forbidden, ErrAnonymousJoinDisabled.Error(), ErrAnonymousJoinDisabled)
	}
	return nil
}

func (service *Service) joinPublic(ctx context.Context, board *Board, user uuid.UUID) (bool, string, int, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.join_public")
	defer span.End()

	_, err := service.sessionService.Create(ctx, sessions.BoardSessionCreateRequest{
		Board: board.ID,
		User:  user,
		Role:  role.ParticipantRole,
	})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create session"))
		return false, "", 0, err
	}

	return false, fmt.Sprintf("/boards/%s/participants/%s", board.ID, user), http.StatusCreated, nil
}

func (service *Service) joinByPassphrase(ctx context.Context, board *Board, user uuid.UUID, request JoinBoardRequest) (bool, string, int, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.join_by_passphrase")
	defer span.End()
	log := logger.FromContext(ctx)

	if request.Passphrase == "" {
		err := errors.New("missing passphrase")
		otel.RecordErrorSpan(span, err, new("missing passphrase"))
		return false, "", 0, CreateBoardError(BadRequest, "missing passphrase", err)
	}

	if board.Passphrase == nil || board.Salt == nil {
		err := errors.New("board passphrase is not configured")
		otel.RecordErrorSpan(span, err, new("board passphrase is not configured"))
		return false, "", 0, CreateBoardError(Internal, "board passphrase is not configured", err)
	}

	matches, err := service.passwordEncoder.Matches(request.Passphrase, *board.Passphrase, *board.Salt)
	if err != nil {
		log.Errorw("failed to decode passphrase")
		otel.RecordErrorSpan(span, err, nil)
		return false, "", 0, CreateBoardError(BadRequest, "failed to decode passphrase", err)
	}

	if !matches {
		err := errors.New("wrong passphrase")
		otel.RecordErrorSpan(span, err, new("wrong passphrase provided"))
		return false, "", 0, CreateBoardError(BadRequest, "wrong passphrase", err)
	}

	upgradePassword := service.passwordEncoder.UpgradeEncoding(*board.Passphrase)
	if upgradePassword {
		encoded, salt, err := service.passwordEncoder.Encode(request.Passphrase)
		if err != nil {
			log.Warn("failed to encode passphrase")
			otel.RecordErrorSpan(span, err, new("failed to encode passphrase"))
		}

		if encoded != nil && salt != nil {
			_, err = service.database.UpdateBoardPassphrase(ctx, DatabaseBoardPassphraseUpdate{
				ID:         board.ID,
				Passphrase: *encoded,
				Salt:       *salt,
			})

			if err != nil {
				log.Warn("failed to update passphrase")
				otel.RecordErrorSpan(span, err, new("failed to update passphrase"))
			}
		}
	}

	return service.joinPublic(ctx, board, user)
}

func (service *Service) joinByInvite(ctx context.Context, board *Board, user uuid.UUID) (bool, string, int, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.join_by_invite")
	defer span.End()

	sessionRequestExists, err := service.sessionRequestService.Exists(ctx, board.ID, user)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to check session requests"))
		return false, "", 0, err
	}

	if !sessionRequestExists {
		if _, err = service.sessionRequestService.Create(ctx, board.ID, user); err != nil {
			otel.RecordErrorSpan(span, err, new("failed to create session request"))
			return false, "", 0, err
		}
	}

	return false, fmt.Sprintf("/boards/%s/requests/%s", board.ID, user), http.StatusSeeOther, nil
}

func (service *Service) mapCreateBoardInsert(ctx context.Context, body CreateBoardRequest) (DatabaseBoardInsert, error) {
	settings := service.settings.Current(ctx)

	accessPolicy := body.AccessPolicy
	if accessPolicy == "" {
		accessPolicy = AccessPolicy(settings.BoardDefaultAccessPolicy)
	}
	if !accessPolicyAllowed(settings, accessPolicy) {
		return DatabaseBoardInsert{}, accessPolicyNotAllowedError(accessPolicy)
	}

	board := DatabaseBoardInsert{
		Name:                  body.Name,
		Description:           body.Description,
		AccessPolicy:          accessPolicy,
		ShowAuthors:           settings.BoardDefaultShowAuthors,
		ShowNotesOfOtherUsers: settings.BoardDefaultShowNotesOfOtherUsers,
		ShowNoteReactions:     settings.BoardDefaultShowNoteReactions,
		AllowStacking:         settings.BoardDefaultAllowStacking,
	}

	switch accessPolicy {
	case Public, ByInvite:
		if body.Passphrase != nil {
			err := CreateBoardError(BadRequest, byPassphrasePolicyMessage, errors.New(byPassphrasePolicyMessage))
			return DatabaseBoardInsert{}, err
		}

	case ByPassphrase:
		if body.Passphrase == nil || len(*body.Passphrase) == 0 {
			err := CreateBoardError(BadRequest, "passphrase must be set on access policy 'BY_PASSPHRASE'", errors.New("passphrase must be set on access policy 'BY_PASSPHRASE'"))
			return DatabaseBoardInsert{}, err
		}

		encodedPassphrase, salt, err := service.passwordEncoder.Encode(*body.Passphrase)
		if err != nil {
			return DatabaseBoardInsert{}, CreateBoardError(Internal, "failed to encode passphrase", err)
		}

		board.Passphrase = encodedPassphrase
		board.Salt = salt
	}

	return board, nil
}

// accessPolicyAllowed reports whether boards may use the access policy on this instance.
func accessPolicyAllowed(settings instancesettings.Effective, policy AccessPolicy) bool {
	return slices.Contains(settings.AllowedAccessPolicies, string(policy))
}

func accessPolicyNotAllowedError(policy AccessPolicy) error {
	return CreateBoardError(BadRequest, fmt.Sprintf("access policy '%s' is not allowed on this instance", policy), ErrAccessPolicyNotAllowed)
}

// checkAccessPolicyChange rejects a change to an access policy that is not allowed on this instance.
// Boards that already use a policy which is no longer allowed may keep it.
func (service *Service) checkAccessPolicyChange(ctx context.Context, boardID uuid.UUID, requested AccessPolicy) error {
	if accessPolicyAllowed(service.settings.Current(ctx), requested) {
		return nil
	}

	current, err := service.database.GetBoard(ctx, boardID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CreateBoardError(NotFound, "no board found", err)
		}
		return CreateBoardError(Internal, getBoardFailureMessage, err)
	}

	if current.AccessPolicy != requested {
		return accessPolicyNotAllowedError(requested)
	}
	return nil
}

func (service *Service) createColumnsOnBoard(ctx context.Context, boardID uuid.UUID, owner uuid.UUID, columnsToCreate []columns.ColumnRequest) (map[uuid.UUID]uuid.UUID, error) {
	useProvidedIndices := hasValidUniqueColumnIndices(columnsToCreate)
	sourceToCreatedColumnMap := make(map[uuid.UUID]uuid.UUID)

	for index, value := range columnsToCreate {
		finalIndex := index
		if useProvidedIndices {
			finalIndex = *value.Index
		}

		column := columns.ColumnRequest{
			Board:          boardID,
			User:           owner,
			Name:           value.Name,
			Description:    value.Description,
			Color:          value.Color,
			Visible:        value.Visible,
			Index:          &finalIndex,
			SourceColumnID: value.SourceColumnID,
		}

		createdColumn, err := service.columnService.Create(ctx, column)
		if err != nil {
			return nil, err
		}

		if value.SourceColumnID == nil {
			continue
		}

		if _, exists := sourceToCreatedColumnMap[*value.SourceColumnID]; exists {
			return nil, fmt.Errorf("duplicate source column id during import mapping: sourceColumnID=%s", value.SourceColumnID)
		}

		sourceToCreatedColumnMap[*value.SourceColumnID] = createdColumn.ID
	}

	if len(sourceToCreatedColumnMap) == 0 {
		return nil, nil
	}

	if len(sourceToCreatedColumnMap) != len(columnsToCreate) {
		return nil, fmt.Errorf("source column id missing during import mapping: expected=%d mapped=%d", len(columnsToCreate), len(sourceToCreatedColumnMap))
	}

	return sourceToCreatedColumnMap, nil
}

func hasValidUniqueColumnIndices(columnsToCreate []columns.ColumnRequest) bool {
	seenIndices := make([]bool, len(columnsToCreate))

	for _, col := range columnsToCreate {
		if col.Index == nil || *col.Index < 0 || *col.Index >= len(columnsToCreate) || seenIndices[*col.Index] {
			return false
		}

		seenIndices[*col.Index] = true
	}

	return true
}

func (service *Service) updatedBoardTimer(ctx context.Context, board DatabaseBoard) {
	_ = service.realtime.BroadcastToBoard(ctx, board.ID, realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: new(Board).From(board),
	})
}

func (service *Service) updatedBoard(ctx context.Context, board DatabaseBoard) {
	_ = service.realtime.BroadcastToBoard(ctx, board.ID, realtime.BoardEvent{
		Type: realtime.BoardEventBoardUpdated,
		Data: new(Board).From(board),
	})

	err := service.syncBoardSettingChange(ctx, board.ID)
	if err != nil {
		logger.Get().Errorw("unable to sync board setting change", "err", err)
	}
}

func (service *Service) syncBoardSettingChange(ctx context.Context, boardID uuid.UUID) error {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.sync")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.sync.board", boardID.String()),
	)

	columnsOnBoard, err := service.columnService.GetAll(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getColumnsFailureMessage))
		return CreateBoardError(Internal, "unable to retrieve columns, following a updated board call", err)
	}

	var columnsID []uuid.UUID
	for _, column := range columnsOnBoard {
		columnsID = append(columnsID, column.ID)
	}

	notesOnBoard, err := service.notesService.GetAll(ctx, boardID, columnsID...)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(getNotesFailureMessage))
		return CreateBoardError(Internal, "unable to retrieve notes, following a updated board call", err)
	}

	err = service.realtime.BroadcastToBoard(ctx, boardID, realtime.BoardEvent{
		Type: realtime.BoardEventNotesSync,
		Data: notesOnBoard,
	})

	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to broadcast notes"))
		return CreateBoardError(Internal, "unable to broadcast notes, following a updated board call", err)
	}

	return nil
}

func (service *Service) deletedBoard(ctx context.Context, board uuid.UUID) {
	ctx, span := tracer.Start(ctx, "scrumlr.boards.service.board.delete")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.boards.service.board.delete.board", board.String()),
	)

	_ = service.realtime.BroadcastToBoard(ctx, board, realtime.BoardEvent{
		Type: realtime.BoardEventBoardDeleted,
	})
}

func NewLastModifiedUpdater(database BoardDatabase, clock timeprovider.TimeProvider) *LastModifiedUpdater {
	return &LastModifiedUpdater{database: database, clock: clock}
}

func (service *Service) createImportedBoard(ctx context.Context, owner uuid.UUID, request ImportBoardRequest) (*Board, map[uuid.UUID]uuid.UUID, error) {
	request.Board.Owner = owner
	importColumns := make([]columns.ColumnRequest, 0, len(request.Columns))

	for i := range request.Columns {
		column := request.Columns[i]
		importColumns = append(importColumns, columns.ColumnRequest{
			Name:           column.Name,
			Description:    column.Description,
			Color:          column.Color,
			Visible:        &request.Columns[i].Visible,
			Index:          &request.Columns[i].Index,
			SourceColumnID: &request.Columns[i].ID,
		})
	}

	createRequest := CreateBoardRequest{
		Name:         request.Board.Name,
		Description:  request.Board.Description,
		AccessPolicy: request.Board.AccessPolicy,
		Passphrase:   request.Board.Passphrase,
		Columns:      importColumns,
		Owner:        owner,
	}

	boardInsert, err := service.mapCreateBoardInsert(ctx, createRequest)
	if err != nil {
		return nil, nil, err
	}

	b, err := service.database.CreateBoard(ctx, boardInsert)
	if err != nil {
		return nil, nil, common.InternalServerError
	}

	columnMap, err := service.createColumnsOnBoard(ctx, b.ID, owner, importColumns)
	if err != nil {
		return nil, nil, err
	}

	if len(importColumns) > 0 && len(columnMap) != len(importColumns) {
		return nil, nil, fmt.Errorf("column mapping mismatch during import creation: imported=%d mapped=%d", len(importColumns), len(columnMap))
	}

	sessionRequest := sessions.BoardSessionCreateRequest{Board: b.ID, User: owner, Role: role.OwnerRole}
	_, err = service.sessionService.Create(ctx, sessionRequest)
	if err != nil {
		return nil, nil, err
	}

	boardCreatedCounter.Add(ctx, 1)

	return new(Board).From(b), columnMap, nil
}

func (service *Service) processImportedNotes(ctx context.Context, boardID uuid.UUID, request ImportBoardRequest, columnMap map[uuid.UUID]uuid.UUID) (*ImportWarnings, error) {
	preparedNotes, err := service.prepareImportNotes(ctx, request.Notes)
	if err != nil {
		return nil, err
	}

	request.Notes = preparedNotes.Notes

	stackRootNotes, stackChildrenByRoot := organizeStackNotes(request.Notes)

	stackNotes, err := service.importStackRoots(ctx, boardID, stackRootNotes, stackChildrenByRoot, columnMap)
	if err != nil {
		return nil, err
	}

	err = service.importStackChildren(ctx, boardID, stackNotes)
	if err != nil {
		return nil, err
	}

	if preparedNotes.RemovedNotesMissingAuthorCount > 0 {
		return &ImportWarnings{RemovedNotesMissingAuthorCount: preparedNotes.RemovedNotesMissingAuthorCount}, nil
	}

	return nil, nil
}

type importNotesPreparationResult struct {
	Notes                          []notes.Note
	RemovedNotesMissingAuthorCount int
}

func (service *Service) prepareImportNotes(ctx context.Context, importNotes []notes.Note) (*importNotesPreparationResult, error) {
	if len(importNotes) == 0 {
		return &importNotesPreparationResult{Notes: importNotes}, nil
	}

	existingAuthors, allAuthorsExist, err := service.collectExistingAuthors(ctx, importNotes)
	if err != nil {
		return nil, err
	}
	if allAuthorsExist {
		return &importNotesPreparationResult{Notes: importNotes}, nil
	}

	filteredResult := filterNotesByExistingAuthors(importNotes, existingAuthors)

	notesByID, stackChildrenByRoot := indexAndGroupStacks(filteredResult.FilteredNotes)

	reorderAndRepairStacks(stackChildrenByRoot, notesByID, filteredResult.OriginalNoteByID)

	reorderStackRootNotes(filteredResult.FilteredNotes)

	return &importNotesPreparationResult{
		Notes:                          filteredResult.FilteredNotes,
		RemovedNotesMissingAuthorCount: filteredResult.RemovedNotesMissingAuthorCount,
	}, nil
}

func (service *Service) collectExistingAuthors(ctx context.Context, importNotes []notes.Note) (map[uuid.UUID]struct{}, bool, error) {
	authors := make([]uuid.UUID, 0, len(importNotes))
	seen := make(map[uuid.UUID]struct{}, len(importNotes))

	for _, note := range importNotes {
		if _, exists := seen[note.Author]; exists {
			continue
		}
		seen[note.Author] = struct{}{}
		authors = append(authors, note.Author)
	}

	existingAuthors, err := service.userService.GetExistingUserIDs(ctx, authors)
	if err != nil {
		return nil, false, fmt.Errorf("could not get existing authors")
	}

	if len(existingAuthors) == len(authors) {
		return nil, true, nil
	}

	existingAuthorsMap := make(map[uuid.UUID]struct{}, len(existingAuthors))
	for _, participant := range existingAuthors {
		existingAuthorsMap[participant] = struct{}{}
	}
	return existingAuthorsMap, false, nil
}

type filteredNotesResult struct {
	FilteredNotes                  []notes.Note
	OriginalNoteByID               map[uuid.UUID]notes.Note
	RemovedNotesMissingAuthorCount int
}

func filterNotesByExistingAuthors(importNotes []notes.Note, existingAuthors map[uuid.UUID]struct{}) *filteredNotesResult {
	originalNoteByID := make(map[uuid.UUID]notes.Note, len(importNotes))
	filteredNotes := make([]notes.Note, 0, len(importNotes))

	for i := range importNotes {
		note := importNotes[i]
		originalNoteByID[note.ID] = note

		if _, exists := existingAuthors[note.Author]; !exists {
			continue
		}
		filteredNotes = append(filteredNotes, note)
	}

	numRemovedNotes := len(importNotes) - len(filteredNotes)

	return &filteredNotesResult{
		FilteredNotes:                  filteredNotes,
		OriginalNoteByID:               originalNoteByID,
		RemovedNotesMissingAuthorCount: numRemovedNotes,
	}
}

func indexAndGroupStacks(filteredNotes []notes.Note) (map[uuid.UUID]*notes.Note, map[uuid.UUID][]*notes.Note) {
	notesByID := make(map[uuid.UUID]*notes.Note, len(filteredNotes))
	stackChildrenByRoot := make(map[uuid.UUID][]*notes.Note)

	for i := range filteredNotes {
		note := &filteredNotes[i]
		notesByID[note.ID] = note

		if note.Position.Stack != nil {
			stackChildrenByRoot[*note.Position.Stack] = append(stackChildrenByRoot[*note.Position.Stack], note)
		}
	}
	return notesByID, stackChildrenByRoot
}

func reorderAndRepairStacks(stackChildrenByRoot map[uuid.UUID][]*notes.Note, notesByID map[uuid.UUID]*notes.Note, originalNoteByID map[uuid.UUID]notes.Note) {
	for stackRootID, stackChildren := range stackChildrenByRoot {
		if len(stackChildren) == 0 {
			continue
		}

		sort.Slice(stackChildren, func(i, j int) bool {
			if stackChildren[i].Position.Rank == stackChildren[j].Position.Rank {
				return stackChildren[i].ID.String() < stackChildren[j].ID.String()
			}
			return stackChildren[i].Position.Rank < stackChildren[j].Position.Rank
		})

		for i := range stackChildren {
			stackChildren[i].Position.Rank = i
		}

		if _, rootExists := notesByID[stackRootID]; rootExists {
			continue
		}

		removedStackRoot, exists := originalNoteByID[stackRootID]
		if !exists {
			continue
		}

		replacementStackRoot := stackChildren[len(stackChildren)-1]
		replacementStackRoot.Position.Stack = nil
		replacementStackRoot.Position.Rank = removedStackRoot.Position.Rank

		for i := 0; i < len(stackChildren)-1; i++ {
			stackID := replacementStackRoot.ID
			stackChildren[i].Position.Stack = &stackID
		}
	}
}

type stackRootChildrenNotes struct {
	StackRoot     notes.Note
	StackChildren []notes.Note
}

func reorderStackRootNotes(processedNotes []notes.Note) {
	stackRootsByColumn := make(map[uuid.UUID][]*notes.Note)
	for i := range processedNotes {
		if processedNotes[i].Position.Stack != nil {
			continue
		}

		columnID := processedNotes[i].Position.Column
		stackRootsByColumn[columnID] = append(stackRootsByColumn[columnID], &processedNotes[i])
	}

	for _, columnNotes := range stackRootsByColumn {
		sort.Slice(columnNotes, func(i, j int) bool {
			if columnNotes[i].Position.Rank == columnNotes[j].Position.Rank {
				return columnNotes[i].ID.String() < columnNotes[j].ID.String()
			}
			return columnNotes[i].Position.Rank < columnNotes[j].Position.Rank
		})

		for i := range columnNotes {
			columnNotes[i].Position.Rank = i
		}
	}
}

func organizeStackNotes(allNotes []notes.Note) (map[uuid.UUID]notes.Note, map[uuid.UUID][]notes.Note) {
	stackRootNotes := make(map[uuid.UUID]notes.Note)
	stackChildrenByRoot := make(map[uuid.UUID][]notes.Note)

	for _, note := range allNotes {
		if note.Position.Stack == nil {
			stackRootNotes[note.ID] = note
		} else {
			stackChildrenByRoot[*note.Position.Stack] = append(stackChildrenByRoot[*note.Position.Stack], note)
		}
	}
	return stackRootNotes, stackChildrenByRoot
}

func (service *Service) importStackRoots(ctx context.Context, boardID uuid.UUID, stackRootNotes map[uuid.UUID]notes.Note, stackChildrenByRoot map[uuid.UUID][]notes.Note, columnMap map[uuid.UUID]uuid.UUID) ([]stackRootChildrenNotes, error) {
	stackNotes := make([]stackRootChildrenNotes, 0, len(stackRootNotes))

	for stackRootID, stackRootNote := range stackRootNotes {
		newColumnID, exists := columnMap[stackRootNote.Position.Column]
		if !exists {
			continue
		}

		note, err := service.notesService.Import(ctx, notes.NoteImportRequest{
			Text: stackRootNote.Text,
			Position: notes.NotePosition{
				Column: newColumnID,
				Stack:  nil,
				Rank:   stackRootNote.Position.Rank,
			},
			Board: boardID,
			User:  stackRootNote.Author,
		})
		if err != nil {
			return nil, err
		}

		stackNotes = append(stackNotes, stackRootChildrenNotes{
			StackRoot:     *note,
			StackChildren: stackChildrenByRoot[stackRootID],
		})
	}

	return stackNotes, nil
}

func (service *Service) importStackChildren(ctx context.Context, boardID uuid.UUID, stackNotes []stackRootChildrenNotes) error {
	for _, stackGroup := range stackNotes {
		for _, note := range stackGroup.StackChildren {
			_, err := service.notesService.Import(ctx, notes.NoteImportRequest{
				Text:  note.Text,
				Board: boardID,
				User:  note.Author,
				Position: notes.NotePosition{
					Column: stackGroup.StackRoot.Position.Column,
					Rank:   note.Position.Rank,
					Stack:  &stackGroup.StackRoot.ID,
				},
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
