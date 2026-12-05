package api

import (
	"os"

	"scrumlr.io/server/boardtemplates"
	"scrumlr.io/server/events"
	"scrumlr.io/server/instancesettings"

	"scrumlr.io/server/sessions"
	"scrumlr.io/server/users"

	"scrumlr.io/server/boards"

	"scrumlr.io/server/votings"

	"scrumlr.io/server/boardreactions"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/notes"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/markbates/goth/gothic"

	"github.com/go-chi/cors"
	"github.com/go-chi/render"
	gorillaSessions "github.com/gorilla/sessions"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessionrequests"
)

type Server struct {
	basePath string

	realtime *realtime.Broker
	auth     auth.Auth

	healthRoutes         chi.Router
	feedbackRoutes       chi.Router
	infoRoutes           chi.Router
	userRoutes           chi.Router
	sessionRoutes        chi.Router
	swaggerRoutes        chi.Router
	boardTemplateRoutes  chi.Router
	columnTemplateRoutes chi.Router

	// recommendedTemplateRoutes serves the instance templates for every signed-in user
	recommendedTemplateRoutes chi.Router
	// adminSettingsRoutes and adminTemplateRoutes are only reachable for instance admins
	adminSettingsRoutes chi.Router
	adminTemplateRoutes chi.Router

	boards          boards.BoardService
	columns         columns.ColumnService
	votings         votings.VotingService
	users           users.UserService
	notes           notes.NotesService
	reactions       reactions.ReactionService
	sessions        sessions.SessionService
	sessionRequests sessionrequests.SessionRequestService
	boardReactions  boardreactions.BoardReactionCreater
	eventListener   events.EventListener

	// settings gives access to the effective instance settings, read on every request
	settings instancesettings.Reader

	// loginProviders decides which providers can be used at /login/{provider}
	loginProviders LoginProviderResolver
	// adminProviderRoutes serves /admin/providers, only reachable for instance admins
	adminProviderRoutes chi.Router
	// adminAdminsRoutes serves /admin/admins, only reachable for instance admins
	adminAdminsRoutes chi.Router
	// adminUsersRegistrars and adminBoardsRegistrars add the routes below /admin/users and /admin/boards, only
	// reachable for instance admins; several features share each router
	adminUsersRegistrars  []func(chi.Router)
	adminBoardsRegistrars []func(chi.Router)
	// adminAuditLogRoutes serves /admin/audit-log, only reachable for instance admins
	adminAuditLogRoutes chi.Router
	// deniedAccess records denied access to the admin area; nil records nothing
	deniedAccess *auditlog.DeniedAccessRecorder

	// userExistence rejects signed-in users that do not exist anymore, by default with an uncached lookup
	userExistence auth.UserExistenceChecker

	checkOrigin bool

	// note: if more options come with time, it might be sensible to wrap them into a struct
	experimentalFileSystemStore bool
	enableSwagger               bool

	joinBoardRateLimit int
	templateRateLimit  int
}

func New(
	basePath string,

	rt *realtime.Broker,
	auth auth.Auth,

	healtRoutes chi.Router,
	feedbackRoutes chi.Router,
	infoRoutes chi.Router,
	userRoutes chi.Router,
	sessionRoutes chi.Router,
	swaggerRoutes chi.Router,
	boardTemplateRoutes chi.Router,
	columnTemplateRoutes chi.Router,
	recommendedTemplateRoutes chi.Router,
	adminSettingsRoutes chi.Router,
	adminTemplateRoutes chi.Router,

	boards boards.BoardService,
	columns columns.ColumnService,
	votings votings.VotingService,
	users users.UserService,
	notes notes.NotesService,
	reactions reactions.ReactionService,
	sessions sessions.SessionService,
	sessionRequests sessionrequests.SessionRequestService,
	boardReactions boardreactions.BoardReactionCreater,
	eventListener events.EventListener,

	settings instancesettings.Reader,

	verbose bool,
	checkOrigin bool,
	experimentalFileSystemStore bool,
	enableSwagger bool,

	joinBoardRateLimit int,
	templateRateLimit int,

	options ...Option,
) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)
	r.Use(middleware.ClientIPFromHeader("X-Real-IP"))
	r.Use(logger.RequestIDMiddleware)
	r.Use(render.SetContentType(render.ContentTypeJSON))
	r.Use(otelhttp.NewMiddleware("scrumlr"))

	if !checkOrigin {
		r.Use(cors.Handler(cors.Options{
			AllowedOrigins: []string{"https://*", "http://*"},

			// AllowOriginFunc:  func(r *http.Request, origin string) bool { return true },
			AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
			AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token"},
			ExposedHeaders:   []string{"Link", "Set-Cookie"},
			AllowCredentials: true,
			MaxAge:           300,
		}))
	}

	if verbose {
		r.Use(logger.ChiZapLogger())
	}

	s := Server{
		basePath: basePath,
		realtime: rt,

		healthRoutes:         healtRoutes,
		feedbackRoutes:       feedbackRoutes,
		infoRoutes:           infoRoutes,
		userRoutes:           userRoutes,
		sessionRoutes:        sessionRoutes,
		swaggerRoutes:        swaggerRoutes,
		boardTemplateRoutes:  boardTemplateRoutes,
		columnTemplateRoutes: columnTemplateRoutes,

		recommendedTemplateRoutes: recommendedTemplateRoutes,
		adminSettingsRoutes:       adminSettingsRoutes,
		adminTemplateRoutes:       adminTemplateRoutes,

		auth:            auth,
		boards:          boards,
		columns:         columns,
		votings:         votings,
		users:           users,
		notes:           notes,
		reactions:       reactions,
		sessions:        sessions,
		sessionRequests: sessionRequests,
		boardReactions:  boardReactions,
		eventListener:   eventListener,

		settings: settings,

		experimentalFileSystemStore: experimentalFileSystemStore,
		checkOrigin:                 checkOrigin,
		enableSwagger:               enableSwagger,

		joinBoardRateLimit: joinBoardRateLimit,
		templateRateLimit:  templateRateLimit,
	}
	for _, option := range options {
		option(&s)
	}
	if s.userExistence == nil {
		s.userExistence = defaultUserExistenceChecker(users)
	}

	// if enabled, this experimental feature allows for larger session cookies *during OAuth authentication* by storing them in a file store.
	// this might be required when using some OIDC providers which exceed the 4KB limit.
	// see https://github.com/markbates/goth/pull/141
	if s.experimentalFileSystemStore {
		logger.Get().Infow("using experimental file system store")
		store := gorillaSessions.NewFilesystemStore(os.TempDir(), []byte("scrumlr.io"))
		store.MaxLength(0x8000) // 32KB should be plenty of space
		gothic.Store = store
	}

	r.Route(s.basePath, func(router chi.Router) {
		s.publicRoutes(router)
		s.protectedRoutes(router)
	})

	return r
}

// Option configures optional settings of the api server.
type Option func(*Server)

// WithLoginProviders sets the registry that gates /login/{provider} and its callback.
func WithLoginProviders(providers LoginProviderResolver) Option {
	return func(s *Server) {
		s.loginProviders = providers
	}
}

// WithAdminProviderRoutes sets the router mounted at /admin/providers.
func WithAdminProviderRoutes(routes chi.Router) Option {
	return func(s *Server) {
		s.adminProviderRoutes = routes
	}
}

// WithAdminAdminsRoutes sets the router mounted at /admin/admins.
func WithAdminAdminsRoutes(routes chi.Router) Option {
	return func(s *Server) {
		s.adminAdminsRoutes = routes
	}
}

// WithUserExistenceChecker sets the check that rejects signed-in users who do not exist anymore on every protected
// route with 401 USER_DELETED.
func WithUserExistenceChecker(checker auth.UserExistenceChecker) Option {
	return func(s *Server) {
		s.userExistence = checker
	}
}

// defaultUserExistenceChecker asks the user service on every request, so a router without a configured checker is
// still safe.
func defaultUserExistenceChecker(users users.UserService) auth.UserExistenceChecker {
	return auth.NewUserExistenceChecker(users)
}

// WithAdminUsersRegistrar adds routes below /admin/users; every registrar gets the same router, in the given order.
func WithAdminUsersRegistrar(register func(chi.Router)) Option {
	return func(s *Server) {
		s.adminUsersRegistrars = append(s.adminUsersRegistrars, register)
	}
}

// WithAdminBoardsRegistrar adds routes below /admin/boards; every registrar gets the same router, in the given order.
func WithAdminBoardsRegistrar(register func(chi.Router)) Option {
	return func(s *Server) {
		s.adminBoardsRegistrars = append(s.adminBoardsRegistrars, register)
	}
}

// routeAll mounts the routes of all registrars on one router at pattern; without registrars nothing is mounted.
func routeAll(r chi.Router, pattern string, registrars []func(chi.Router)) {
	if len(registrars) == 0 {
		return
	}
	r.Route(pattern, func(r chi.Router) {
		for _, register := range registrars {
			register(r)
		}
	})
}

func (s *Server) publicRoutes(r chi.Router) chi.Router {
	return r.Group(func(r chi.Router) {
		r.Mount("/info", s.infoRoutes)
		r.Mount("/health", s.healthRoutes)
		r.Mount("/feedback", s.feedbackRoutes)
		r.Route("/login", func(r chi.Router) {
			r.Delete("/", s.logout)
			r.With(s.AnonymousLoginDisabledContext).Post("/anonymous", s.signInAnonymously)

			r.Route("/{provider}", func(r chi.Router) {
				r.Use(s.LoginProviderContext)
				r.Get("/", s.beginAuthProviderVerification)
				r.Get("/callback", s.verifyAuthProviderCallback)
			})
		})

		if s.enableSwagger {
			r.Mount("/swagger", s.swaggerRoutes)
		}

	})
}

func (s *Server) protectedRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(s.auth.Verifier())
		r.Use(s.auth.Authenticator())
		r.Use(auth.NewAuthContext(s.userExistence))

		r.With(
			s.BoardTemplateRateLimiter,
			s.AnonymousCustomTemplateCreationContext,
		).Mount("/templates", s.boardTemplateRoutes)

		// the instance templates are available for every signed-in user, also when custom templates are disabled
		r.With(s.BoardTemplateRateLimiter).Mount("/templates/recommended", s.recommendedTemplateRoutes)

		r.With(
			s.BoardTemplateRateLimiter,
			s.AnonymousCustomTemplateCreationContext,
			boardtemplates.BoardTemplateContext,
		).Mount("/templates/{id}/columns", s.columnTemplateRoutes)

		r.With(s.AnonymousBoardCreationContext).Post("/boards", s.createBoard)
		r.With(s.AnonymousBoardCreationContext).Post("/import", s.importBoard)
		r.With(s.AnonymousHistoryContext).Get("/boards", s.getBoards)

		r.Route("/admin", func(r chi.Router) {
			r.Use(s.InstanceAdminContext)
			r.Mount("/settings", s.adminSettingsRoutes)
			r.Mount("/templates", s.adminTemplateRoutes)
			if s.adminProviderRoutes != nil {
				r.Mount("/providers", s.adminProviderRoutes)
			}
			if s.adminAdminsRoutes != nil {
				r.Mount("/admins", s.adminAdminsRoutes)
			}
			routeAll(r, "/users", s.adminUsersRegistrars)
			routeAll(r, "/boards", s.adminBoardsRegistrars)
			if s.adminAuditLogRoutes != nil {
				r.Mount("/audit-log", s.adminAuditLogRoutes)
			}
		})
		r.Route("/boards/{id}", func(r chi.Router) {
			r.With(s.BoardParticipantContext).Get("/", s.getBoard)
			r.With(s.BoardParticipantContext).Get("/export", s.exportBoard)
			r.With(s.BoardModeratorContext).Post("/timer", s.setTimer)
			r.With(s.BoardModeratorContext).Delete("/timer", s.deleteTimer)
			r.With(s.BoardModeratorContext).Post("/timer/increment", s.incrementTimer)
			r.With(s.BoardModeratorContext).Put("/", s.updateBoard)
			r.With(s.BoardOwnerContext).Delete("/", s.deleteBoard)

			s.initBoardSessionRequestResources(r)
			s.initBoardSessionResources(r)
			s.initColumnResources(r)
			s.initNoteResources(r)
			s.initReactionResources(r)
			s.initVotingResources(r)
			s.initVoteResources(r)
			s.initBoardReactionResources(r)
		})

		r.Mount("/", s.userRoutes)
	})
}

func (s *Server) initVoteResources(r chi.Router) {
	r.Route("/votes", func(r chi.Router) {
		r.Use(s.BoardParticipantContext)
		r.Get("/", s.getVotes)

		r.Group(func(r chi.Router) {
			r.Use(s.BoardEditableContext)
			r.Post("/", s.addVote)
			r.Delete("/", s.removeVote)
		})
	})
}

func (s *Server) initVotingResources(r chi.Router) {
	r.Route("/votings", func(r chi.Router) {
		r.With(s.BoardParticipantContext).Get("/", s.getVotings)
		r.With(s.BoardModeratorContext).Post("/", s.createVoting)

		r.Route("/{voting}", func(r chi.Router) {
			r.Use(s.VotingContext)
			r.With(s.BoardParticipantContext).Get("/", s.getVoting)
			r.With(s.BoardModeratorContext).Put("/", s.updateVoting)
		})
	})
}

func (s *Server) initBoardSessionResources(r chi.Router) {
	r.Route("/participants", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(s.JoinBoardRateLimiter)
			r.Post("/", s.joinBoard) //board
		})
		r.Mount("/", s.sessionRoutes)
	})
}

func (s *Server) initBoardSessionRequestResources(r chi.Router) {
	r.Route("/requests", func(r chi.Router) {
		r.With(s.BoardModeratorContext).Get("/", s.getBoardSessionRequests)
		r.With(s.BoardCandidateContext).Get("/{user}", s.getBoardSessionRequest)
		r.With(s.BoardModeratorContext).Put("/{user}", s.updateBoardSessionRequest)
	})
}

func (s *Server) initColumnResources(r chi.Router) {
	r.Route("/columns", func(r chi.Router) {
		r.With(s.BoardParticipantContext).Get("/", s.getColumns)
		r.With(s.BoardModeratorContext).Post("/", s.createColumn)

		r.Route("/{column}", func(r chi.Router) {
			r.Use(s.ColumnContext)

			r.With(s.BoardParticipantContext).Get("/", s.getColumn)
			r.With(s.BoardModeratorContext).Put("/", s.updateColumn)
			r.With(s.BoardModeratorContext).Delete("/", s.deleteColumn)
		})
	})
}

func (s *Server) initNoteResources(r chi.Router) {
	r.Route("/notes", func(r chi.Router) {
		r.Use(s.BoardParticipantContext)

		r.Get("/", s.getNotes)
		r.With(s.BoardEditableContext).Post("/", s.createNote)

		r.Route("/{note}", func(r chi.Router) {
			r.Use(s.NoteContext)

			r.Get("/", s.getNote)
			r.With(s.BoardEditableContext).Put("/", s.updateNote)
			r.With(s.BoardEditableContext).Delete("/", s.deleteNote)
		})
	})
}

func (s *Server) initReactionResources(r chi.Router) {
	r.Route("/reactions", func(r chi.Router) {
		r.Use(s.BoardParticipantContext)

		r.Get("/", s.getReactions)
		r.With(s.BoardEditableContext).Post("/", s.createReaction)

		r.Route("/{reaction}", func(r chi.Router) {
			r.Use(s.ReactionContext)

			r.Get("/", s.getReaction)
			r.With(s.BoardEditableContext).Delete("/", s.removeReaction)
			r.With(s.BoardEditableContext).Put("/", s.updateReaction)
		})
	})
}

func (s *Server) initBoardReactionResources(r chi.Router) {
	r.Route("/board-reactions", func(r chi.Router) {
		r.Use(s.BoardParticipantContext)

		r.Post("/", s.createBoardReaction)
	})
}

// buildRelativeURL constructs an relative URL from path and the basePath.
// If basePath is not "/", it prepends it.
func (s *Server) buildRelativeURL(path string) string {
	result := ""
	if s.basePath != "/" {
		result += s.basePath
	}
	return result + path
}
