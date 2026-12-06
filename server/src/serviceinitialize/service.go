package serviceinitialize

import (
	"context"
	"net/http"

	"uuid"

	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/cache"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/dataprotection"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/events"
	"scrumlr.io/server/info"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/users"
	"scrumlr.io/server/websocket"

	"scrumlr.io/server/votings"

	"scrumlr.io/server/boardtemplates"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/notes"

	"github.com/uptrace/bun"
	"scrumlr.io/server/boardreactions"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/health"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/revocation"
	"scrumlr.io/server/sessionrequests"
)

type ServiceInitializer struct {
	clock           timeprovider.TimeProvider
	passwordEncoder encoder.PasswordEncoder
	db              *bun.DB
	broker          *realtime.Broker
	checkOrigin     bool
	cache           *cache.Cache
	client          *http.Client
	// contentKeys seals and opens board contents; nil until InitializeContentKeyService started it
	contentKeys *contentkeys.Service
}

func NewServiceInitializer(db *bun.DB, broker *realtime.Broker, cache *cache.Cache, passwordEncoder encoder.PasswordEncoder) ServiceInitializer {
	initializer := new(ServiceInitializer)
	initializer.clock = timeprovider.NewClock()
	initializer.passwordEncoder = passwordEncoder
	initializer.db = db
	initializer.broker = broker
	initializer.checkOrigin = false
	initializer.cache = cache
	initializer.client = &http.Client{}

	return *initializer
}

func (init *ServiceInitializer) InitializeBoardService(sessionService sessions.SessionService, sessionRequestService sessionrequests.SessionRequestService, columnService columns.ColumnService, noteService notes.NotesService, reactionService reactions.ReactionService, votingService votings.VotingService, userService users.UserService, settings instancesettings.Reader) boards.BoardService {
	boardDB := boards.NewBoardDatabase(init.db, init.clock)
	boardService := boards.NewBoardService(boardDB, init.broker, sessionService, sessionRequestService, columnService, noteService, reactionService, votingService, userService, init.clock, init.passwordEncoder, settings, init.boardKeyForgetter())

	return boardService
}

func (init *ServiceInitializer) InitializeColumnService(noteService notes.NotesService) columns.ColumnService {
	columnDb := columns.NewColumnsDatabase(init.db)
	boardsDB := boards.NewBoardDatabase(init.db, init.clock)
	boardLastModifiedUpdater := boards.NewLastModifiedUpdater(boardsDB, init.clock)
	columnService := columns.NewColumnService(columnDb, init.broker, noteService, boardLastModifiedUpdater)

	return columnService
}

func (init *ServiceInitializer) InitializeBoardReactionService() boardreactions.BoardReactionCreater {
	boardreactionService := boardreactions.NewBoardReactionService(init.broker)

	return boardreactionService
}

func (init *ServiceInitializer) InitializeBoardTemplateService(columnTemplateService columntemplates.ColumnTemplateService) boardtemplates.BoardTemplateService {
	boardTemplateDb := boardtemplates.NewBoardTemplateDatabase(init.db)
	boardTemplateService := boardtemplates.NewBoardTemplateService(boardTemplateDb, columnTemplateService, init.clock)

	return boardTemplateService
}

// InitializeInstanceTemplateService creates the service for the templates an instance admin recommends to all users.
func (init *ServiceInitializer) InitializeInstanceTemplateService() boardtemplates.InstanceTemplateService {
	return boardtemplates.NewInstanceTemplateService(boardtemplates.NewBoardTemplateDatabase(init.db))
}

func (init *ServiceInitializer) InitializeColumnTemplateService() columntemplates.ColumnTemplateService {
	columnTemplateDb := columntemplates.NewColumnTemplateDatabase(init.db)
	columntemplateService := columntemplates.NewColumnTemplateService(columnTemplateDb)

	return columntemplateService
}

func (init *ServiceInitializer) InitializeFeedbackService(webhookUrl string) feedback.FeedbackService {
	feedbackService := feedback.NewFeedbackService(init.client, webhookUrl)

	return feedbackService
}

func (init *ServiceInitializer) InitializeHealthService() health.HealthService {
	healthDb := health.NewHealthDatabaseChecker(init.db)
	healthService := health.NewHealthService(healthDb, init.broker)

	return healthService
}

func (init *ServiceInitializer) InitializeInfoService(authService auth.Auth, feedbackService feedback.FeedbackService, settings instancesettings.Reader, options ...info.Option) info.InfoService {
	infoService := info.NewInfoService(authService, feedbackService, init.clock, settings, options...)
	return infoService
}

// InitializeInstanceSettingsService creates the service that stores and caches the instance settings.
func (init *ServiceInitializer) InitializeInstanceSettingsService(loginMethods instancesettings.LoginMethodChecker) *instancesettings.Service {
	return instancesettings.NewService(instancesettings.NewSettingsDatabase(init.db), init.clock, loginMethods)
}

func (init *ServiceInitializer) InitializeReactionService() reactions.ReactionService {
	reactionsDb := reactions.NewReactionsDatabase(init.db)
	reactionService := reactions.NewReactionService(reactionsDb, init.broker)

	return reactionService
}

func (init *ServiceInitializer) InitializeSessionService(columnService columns.ColumnService, noteService notes.NotesService) sessions.SessionService {
	sessionDb := sessions.NewSessionDatabase(init.db)
	sessionService := sessions.NewSessionService(sessionDb, init.broker, columnService, noteService)

	return sessionService
}

func (init *ServiceInitializer) InitializeSessionRequestService(sessionService sessions.SessionService) sessionrequests.SessionRequestService {
	sessionRequestDb := sessionrequests.NewSessionRequestDatabase(init.db)
	sessionRequestService := sessionrequests.NewSessionRequestService(sessionRequestDb, init.broker, sessionService)

	return sessionRequestService
}

func (init *ServiceInitializer) InitializeWebSocketService() websocket.Upgrader {
	return websocket.NewWebSocketUpgrader()
}

func (init *ServiceInitializer) InitializeUserService(sessionService sessions.SessionService, noteService notes.NotesService) users.UserService {
	userDb := users.NewUserDatabase(init.db)
	userService := users.NewUserService(userDb, init.broker, sessionService, noteService)
	return userService
}

// InitializeInstanceAdminService creates the service that manages the instance admins.
func (init *ServiceInitializer) InitializeInstanceAdminService() users.InstanceAdminService {
	return users.NewInstanceAdminService(users.NewUserDatabase(init.db))
}

// InitializeContentKeyService checks the content encryption configuration against the database, stores a changed
// mode with an audit entry and starts the service holding the keys of encrypted board contents. The notes, board and
// data protection services initialized afterwards use it to seal and open note texts and to forget the keys of
// deleted boards; call it before them.
func (init *ServiceInitializer) InitializeContentKeyService(ctx context.Context, cfg contentkeys.Config, audit auditlog.Writer) (*contentkeys.Service, error) {
	service, err := contentkeys.Start(ctx, cfg, contentkeys.NewDatabase(init.db), audit)
	if err != nil {
		return nil, err
	}
	init.contentKeys = service
	return service, nil
}

// ContentKeys seals and opens note texts and forgets the keys of deleted boards (*contentkeys.Service).
type ContentKeys interface {
	notes.NoteTextCipher
	ForgetBoard(boardID uuid.UUID)
}

// UseContentKeys sets the content key service of the services initialized afterwards.
func (init *ServiceInitializer) UseContentKeys(keys ContentKeys) {
	panic("not implemented")
}

// noteTextCipher is the content key service for the notes; without one the notes are stored as plaintext.
func (init *ServiceInitializer) noteTextCipher() notes.NoteTextCipher {
	if init.contentKeys == nil {
		return nil
	}
	return init.contentKeys
}

// boardKeyForgetter is the content key service for board deletions; without one there are no keys to forget.
func (init *ServiceInitializer) boardKeyForgetter() boards.BoardKeyForgetter {
	if init.contentKeys == nil {
		return nil
	}
	return init.contentKeys
}

// deletedBoardKeyForgetter is the content key service for the deletions of admins.
func (init *ServiceInitializer) deletedBoardKeyForgetter() dataprotection.BoardKeyForgetter {
	if init.contentKeys == nil {
		return nil
	}
	return init.contentKeys
}

// InitializeAuditWriter creates the writer that records the changes of instance admins in the audit log.
func (init *ServiceInitializer) InitializeAuditWriter() auditlog.Writer {
	return auditlog.NewWriter(auditlog.NewDatabase(init.db))
}

// InitializeAuditLogService creates the service that reads the audit log; retentionDays is only shown to admins.
func (init *ServiceInitializer) InitializeAuditLogService(retentionDays int) auditlog.Service {
	return auditlog.NewService(auditlog.NewDatabase(init.db), retentionDays)
}

// InitializeAdminLookupService creates the service that finds users and boards for admins; searches are recorded
// with audit before they are answered.
func (init *ServiceInitializer) InitializeAdminLookupService(audit auditlog.Writer) adminlookup.Service {
	return adminlookup.NewService(adminlookup.NewDatabase(init.db), audit)
}

// InitializeDataProtectionService creates the service that deletes users and boards and transfers boards for
// admins. Changes are written with their audit entries in one transaction; after the commit the boards are told
// and the sessions of deleted users are revoked on all replicas. backupRetentionDays nil shows a general notice.
func (init *ServiceInitializer) InitializeDataProtectionService(audit auditlog.Writer, boardService boards.BoardService, noteService notes.NotesService, sessionService sessions.SessionService, backupRetentionDays *int) dataprotection.Service {
	return dataprotection.NewService(
		dataprotection.NewDatabase(init.db),
		audit,
		dataprotection.NewNotifier(init.broker, boardService, noteService, sessionService),
		revocation.NewPublisher(init.broker, init.clock),
		init.clock,
		backupRetentionDays,
		init.deletedBoardKeyForgetter(),
	)
}

func (init *ServiceInitializer) InitializeNotesService() notes.NotesService {
	notesDB := notes.NewNotesDatabase(init.db, init.noteTextCipher())
	boardsDB := boards.NewBoardDatabase(init.db, init.clock)
	boardLastModifiedUpdater := boards.NewLastModifiedUpdater(boardsDB, init.clock)
	notesService := notes.NewNotesService(notesDB, init.broker, init.cache, boardLastModifiedUpdater)

	return notesService
}

func (init *ServiceInitializer) InitializeVotingService() votings.VotingService {
	votingDB := votings.NewVotingDatabase(init.db)
	votingService := votings.NewVotingService(votingDB, init.broker)

	return votingService
}

func (init *ServiceInitializer) InitializeEventFilter(boardService boards.BoardService, columnService columns.ColumnService, sessionService sessions.SessionService) eventfilter.EventFilter {
	filterRules := []eventfilter.FilterRule{
		eventfilter.NewColumnRuleFilter(sessionService),
		eventfilter.NewNoteRuleFilter(boardService, columnService, sessionService),
		eventfilter.NewVotingRuleFilter(boardService, columnService, sessionService),
		eventfilter.NewVoteRuleFilter(),
	}

	filter := eventfilter.NewEventFilter(filterRules...)

	return filter
}

func (init *ServiceInitializer) InitializeEventListener(ws websocket.Upgrader, filter eventfilter.EventFilter, sessionService sessions.SessionService, noteService notes.NotesService) events.EventListener {
	boardConnection := events.NewBoardConnectionManager(init.broker, init.clock, filter)
	sessionRequestconnection := events.NewSessionRequestConnectionManager(init.broker, init.clock)
	listener := events.NewEventListener(ws, init.checkOrigin, boardConnection, sessionRequestconnection, sessionService, noteService)

	return listener
}

// InitializeUserExistenceChecker creates the existence check of signed-in users with a short positive cache per
// replica. The same instance must be used by the api and the revocation subscriber, so revocations clear the cache.
func (init *ServiceInitializer) InitializeUserExistenceChecker(userService users.UserService) *auth.CachedUserExistenceChecker {
	return auth.NewCachedUserExistenceChecker(auth.NewUserExistenceChecker(userService), init.clock)
}

// InitializeEventListenerWithRevocation creates the event listener and the subscriber that handles revoked users:
// the subscriber clears the user from the cache and closes the user's board and session request websockets.
// The subscriber must be started.
func (init *ServiceInitializer) InitializeEventListenerWithRevocation(ws websocket.Upgrader, filter eventfilter.EventFilter, sessionService sessions.SessionService, noteService notes.NotesService, cache revocation.CacheInvalidator) (events.EventListener, *revocation.Subscriber) {
	boardConnection := events.NewBoardConnectionManager(init.broker, init.clock, filter)
	sessionRequestConnection := events.NewSessionRequestConnectionManager(init.broker, init.clock)
	listener := events.NewEventListener(ws, init.checkOrigin, boardConnection, sessionRequestConnection, sessionService, noteService)
	subscriber := revocation.NewSubscriber(init.broker, cache, boardConnection, sessionRequestConnection)

	return listener, subscriber
}
