package serviceinitialize

import (
	"testing"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/cache"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessionrequests"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/users"
	"scrumlr.io/server/votings"
	"scrumlr.io/server/websocket"

	"github.com/stretchr/testify/assert"
	"uuid"
)

// offContentKeys is the content key service of an instance without content encryption.
type offContentKeys struct{ notes.PlaintextCipher }

func (offContentKeys) ForgetBoard(uuid.UUID) {}

func TestServicesWithContentKeys_RefuseToStartWithoutTheContentKeyService(t *testing.T) {
	starts := map[string]func(initializer *ServiceInitializer){
		"notes": func(initializer *ServiceInitializer) { initializer.InitializeNotesService() },
		"boards": func(initializer *ServiceInitializer) {
			initializer.InitializeBoardService(sessions.NewMockSessionService(t), sessionrequests.NewMockSessionRequestService(t), columns.NewMockColumnService(t), notes.NewMockNotesService(t), reactions.NewMockReactionService(t), votings.NewMockVotingService(t), users.NewMockUserService(t), instancesettings.NewMockSettingsService(t))
		},
		"data protection": func(initializer *ServiceInitializer) {
			initializer.InitializeDataProtectionService(auditlog.NewMockWriter(t), boards.NewMockBoardService(t), notes.NewMockNotesService(t), sessions.NewMockSessionService(t), nil)
		},
	}
	for name, start := range starts {
		t.Run(name, func(t *testing.T) {
			initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

			assert.Panics(t, func() { start(&initializer) }, "without the content key service notes would silently be stored as plaintext")
		})
	}
}

func TestNewServiceInitializer(t *testing.T) {
	b := &realtime.Broker{}
	c := &cache.Cache{}
	passwordEncoder := encoder.NewMockPasswordEncoder(t)

	initializer := NewServiceInitializer(nil, b, c, passwordEncoder)

	assert.Nil(t, initializer.db)
	assert.Equal(t, b, initializer.broker)
	assert.Equal(t, c, initializer.cache)
	assert.NotNil(t, initializer.clock)
	assert.NotNil(t, initializer.passwordEncoder)
	assert.NotNil(t, initializer.client)
	assert.False(t, initializer.checkOrigin)
}

func TestInitializeBoardService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	columnService := columns.NewMockColumnService(t)
	sessionService := sessions.NewMockSessionService(t)
	sessionRequestService := sessionrequests.NewMockSessionRequestService(t)
	noteService := notes.NewMockNotesService(t)
	userSession := users.NewMockUserService(t)
	votingService := votings.NewMockVotingService(t)
	reactionService := reactions.NewMockReactionService(t)

	settings := instancesettings.NewMockSettingsService(t)

	initializer.UseContentKeys(offContentKeys{})
	boardService := initializer.InitializeBoardService(sessionService, sessionRequestService, columnService, noteService, reactionService, votingService, userSession, settings)

	assert.NotNil(t, boardService)
}

func TestInitializeColumnService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	noteService := notes.NewMockNotesService(t)

	columnService := initializer.InitializeColumnService(noteService)

	assert.NotNil(t, columnService)
}

func TestInitializeSessionService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	columnService := columns.NewMockColumnService(t)
	noteService := notes.NewMockNotesService(t)

	sessionService := initializer.InitializeSessionService(columnService, noteService)

	assert.NotNil(t, sessionService)
}

func TestInitializeSessionRequestService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	sessionService := sessions.NewMockSessionService(t)

	sessionRequestService := initializer.InitializeSessionRequestService(sessionService)

	assert.NotNil(t, sessionRequestService)
}

func TestInitializeNoteService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	initializer.UseContentKeys(offContentKeys{})
	noteService := initializer.InitializeNotesService()

	assert.NotNil(t, noteService)
}

func TestInitializeUserService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	sessionService := sessions.NewMockSessionService(t)
	noteService := notes.NewMockNotesService(t)

	userService := initializer.InitializeUserService(sessionService, noteService)

	assert.NotNil(t, userService)
}

func TestInitializeVotingService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	votingService := initializer.InitializeVotingService()

	assert.NotNil(t, votingService)
}

func TestInitializeReactionService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	reactionService := initializer.InitializeReactionService()

	assert.NotNil(t, reactionService)
}

func TestInitializeBoardReactionService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	boardReactionService := initializer.InitializeBoardReactionService()

	assert.NotNil(t, boardReactionService)
}

func TestInitializeBoardTemplateService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	columnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := initializer.InitializeBoardTemplateService(columnTemplateService)

	assert.NotNil(t, boardTemplateService)
}

func TestInitializeInstanceTemplateService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	instanceTemplateService := initializer.InitializeInstanceTemplateService()

	assert.NotNil(t, instanceTemplateService)
}

func TestInitializeColumnTemplateService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	columnTemplateService := initializer.InitializeColumnTemplateService()

	assert.NotNil(t, columnTemplateService)
}

func TestInitializeFeedbackService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	feedbackService := initializer.InitializeFeedbackService("https://example.com/webhook")

	assert.NotNil(t, feedbackService)
}

func TestInitializeHealthService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	healthService := initializer.InitializeHealthService()

	assert.NotNil(t, healthService)
}

func TestInitializeInfoService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	auth := auth.NewMockAuth(t)
	feedbackService := feedback.NewMockFeedbackService(t)

	settings := instancesettings.NewMockSettingsService(t)

	infoService := initializer.InitializeInfoService(auth, feedbackService, settings)

	assert.NotNil(t, infoService)
}

func TestInitializeInstanceSettingsService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	settingsService := initializer.InitializeInstanceSettingsService(instancesettings.NewMockLoginMethodChecker(t))

	assert.NotNil(t, settingsService)
}

func TestInitializeWebsocketService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	webSocketService := initializer.InitializeWebSocketService()

	assert.NotNil(t, webSocketService)
}

func TestInitializeEventFilter(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	boardService := boards.NewMockBoardService(t)
	columnService := columns.NewMockColumnService(t)
	sessionService := sessions.NewMockSessionService(t)

	filter := initializer.InitializeEventFilter(boardService, columnService, sessionService)

	assert.NotNil(t, filter)
}

func TestInitializeEventListener(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	webSocket := websocket.NewMockUpgrader(t)
	eventFilter := eventfilter.NewMockEventFilter(t)
	sessionService := sessions.NewMockSessionService(t)
	noteService := notes.NewMockNotesService(t)

	eventListener := initializer.InitializeEventListener(webSocket, eventFilter, sessionService, noteService)

	assert.NotNil(t, eventListener)
}

func TestInitializeUserExistenceChecker(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	checker := initializer.InitializeUserExistenceChecker(users.NewMockUserService(t))

	assert.NotNil(t, checker)
}

func TestInitializeEventListenerWithRevocation(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	checker := initializer.InitializeUserExistenceChecker(users.NewMockUserService(t))
	eventListener, subscriber := initializer.InitializeEventListenerWithRevocation(websocket.NewMockUpgrader(t), eventfilter.NewMockEventFilter(t), sessions.NewMockSessionService(t), notes.NewMockNotesService(t), checker)

	assert.NotNil(t, eventListener)
	assert.NotNil(t, subscriber)
}

func TestInitializeAuditWriter(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	assert.NotNil(t, initializer.InitializeAuditWriter())
}

func TestInitializeAuditLogService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	assert.NotNil(t, initializer.InitializeAuditLogService(auditlog.DefaultRetentionDays))
}

func TestInitializeAdminLookupService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))

	assert.NotNil(t, initializer.InitializeAdminLookupService(auditlog.NewMockWriter(t)))
}

func TestInitializeDataProtectionService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))
	initializer.UseContentKeys(offContentKeys{})
	days := 30

	for name, backupDays := range map[string]*int{"without backup rotation": nil, "with backup rotation": &days} {
		t.Run(name, func(t *testing.T) {
			service := initializer.InitializeDataProtectionService(auditlog.NewMockWriter(t), boards.NewMockBoardService(t), notes.NewMockNotesService(t), sessions.NewMockSessionService(t), backupDays)

			assert.NotNil(t, service)
		})
	}
}
