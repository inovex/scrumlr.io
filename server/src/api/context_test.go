package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/sessionrequests"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/users"
)

func TestAnonymousBoardCreationContext(t *testing.T) {
	userID := uuid.New()

	tests := []struct {
		name                        string
		allowAnonymousBoardCreation bool
		userAccountType             common.AccountType
		expectedStatus              int
		expectedToCallNext          bool
	}{
		{
			name:                        "authenticated user can create boards when flag is disabled",
			allowAnonymousBoardCreation: false,
			userAccountType:             common.Google,
			expectedStatus:              http.StatusOK,
			expectedToCallNext:          true,
		},
		{
			name:                        "authenticated user can create boards when flag is enabled",
			allowAnonymousBoardCreation: true,
			userAccountType:             common.Google,
			expectedStatus:              http.StatusOK,
			expectedToCallNext:          true,
		},
		{
			name:                        "anonymous user can create boards when flag is enabled",
			allowAnonymousBoardCreation: true,
			userAccountType:             common.Anonymous,
			expectedStatus:              http.StatusOK,
			expectedToCallNext:          true,
		},
		{
			name:                        "anonymous user receives 403 forbidden when allowAnonymousBoardCreation is false",
			allowAnonymousBoardCreation: false,
			userAccountType:             common.Anonymous,
			expectedStatus:              http.StatusForbidden,
			expectedToCallNext:          false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock user service with test user
			mockUsers := users.NewMockUserService(t)
			mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{
				ID:          userID,
				Name:        "Test User",
				AccountType: tt.userAccountType,
			}, nil)

			// Create server with test configuration
			server := &Server{
				users:                       mockUsers,
				allowAnonymousBoardCreation: tt.allowAnonymousBoardCreation,
			}

			// Create test request with user context
			req := httptest.NewRequest("POST", "/boards", nil)
			ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userID)
			req = req.WithContext(ctx)

			// Create response recorder
			rr := httptest.NewRecorder()

			// Track if next handler was called
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})

			// Call the middleware
			handler := server.AnonymousBoardCreationContext(next)
			handler.ServeHTTP(rr, req)

			// Verify results
			assert.Equal(t, tt.expectedStatus, rr.Code, "Expected status code %d, got %d", tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedToCallNext, nextCalled, "Expected next handler called: %v, got: %v", tt.expectedToCallNext, nextCalled)

			if tt.expectedStatus == http.StatusForbidden {
				assert.Contains(t, rr.Body.String(), "not authorized to create boards anonymously")
			}
		})
	}
}

func TestAnonymousBoardCreationContext_UserNotFound(t *testing.T) {
	userID := uuid.New()

	// Create mock user service that returns error when user not found
	mockUsers := users.NewMockUserService(t)
	mockUsers.EXPECT().Get(mock.Anything, userID).Return(nil, assert.AnError)

	server := &Server{
		users:                       mockUsers,
		allowAnonymousBoardCreation: true,
	}

	req := httptest.NewRequest("POST", "/boards", nil)
	ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userID)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	handler := server.AnonymousBoardCreationContext(next)
	handler.ServeHTTP(rr, req)

	// Should return internal server error when user is not found
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.False(t, nextCalled)
}

func TestBoardOwnerContext_Exists(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	sessionMock := sessions.NewMockSessionService(t)
	sessionMock.EXPECT().OwnerSessionExists(mock.Anything, boardId, userId).
		Return(true, nil)

	server := &Server{
		sessions: sessionMock,
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/boards/%s", boardId), nil)
	ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userId)
	chiCtx := chi.NewRouteContext()
	chiCtx.URLParams.Add("id", boardId.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, chiCtx)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	handler := server.BoardOwnerContext(next)
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.True(t, nextCalled)
}

func TestBoardOwnerContext_DoesNotExists(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	sessionMock := sessions.NewMockSessionService(t)
	sessionMock.EXPECT().OwnerSessionExists(mock.Anything, boardId, userId).
		Return(false, nil)

	server := &Server{
		sessions: sessionMock,
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/boards/%s", boardId), nil)
	ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userId)
	chiCtx := chi.NewRouteContext()
	chiCtx.URLParams.Add("id", boardId.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, chiCtx)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	handler := server.BoardOwnerContext(next)
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.False(t, nextCalled)
}

func TestBoardModeratorContext_Exists(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	sessionMock := sessions.NewMockSessionService(t)
	sessionMock.EXPECT().ModeratorSessionExists(mock.Anything, boardId, userId).
		Return(true, nil)

	server := &Server{
		sessions: sessionMock,
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/boards/%s", boardId), nil)
	ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userId)
	chiCtx := chi.NewRouteContext()
	chiCtx.URLParams.Add("id", boardId.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, chiCtx)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	handler := server.BoardModeratorContext(next)
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.True(t, nextCalled)
}

func TestBoardModeratorContext_DoesNotExists(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	sessionMock := sessions.NewMockSessionService(t)
	sessionMock.EXPECT().ModeratorSessionExists(mock.Anything, boardId, userId).
		Return(false, nil)

	server := &Server{
		sessions: sessionMock,
	}

	req := httptest.NewRequest("GET", fmt.Sprintf("/boards/%s", boardId), nil)
	ctx := context.WithValue(req.Context(), identifiers.UserIdentifier, userId)
	chiCtx := chi.NewRouteContext()
	chiCtx.URLParams.Add("id", boardId.String())
	ctx = context.WithValue(ctx, chi.RouteCtxKey, chiCtx)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
	})

	handler := server.BoardModeratorContext(next)
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.False(t, nextCalled)
}

func TestBoardCandidateContextMiddleware(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	for _, test := range []struct {
		name   string
		param  string
		exists bool
		err    error
		code   int
		next   bool
	}{
		{"invalid id", "invalid", false, nil, http.StatusBadRequest, false},
		{"service error", boardID.String(), false, errors.New("failed"), http.StatusInternalServerError, false},
		{"request missing", boardID.String(), false, nil, http.StatusNotFound, false},
		{"candidate exists", boardID.String(), true, nil, http.StatusNoContent, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			requestService := sessionrequests.NewMockSessionRequestService(t)
			if test.param != "invalid" {
				requestService.EXPECT().Exists(mock.Anything, boardID, userID).Return(test.exists, test.err)
			}
			server := &Server{sessionRequests: requestService}
			request := handlerRequestForContext(identifiers.UserIdentifier, userID)
			routeContext := chi.NewRouteContext()
			routeContext.URLParams.Add("id", test.param)
			request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))

			recorder := httptest.NewRecorder()
			nextCalled := false
			server.BoardCandidateContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(recorder, request)
			if recorder.Code != test.code || nextCalled != test.next {
				t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
			}
		})
	}
}

func TestBoardParticipantContextAccess(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	for _, test := range []struct {
		name   string
		param  string
		exists bool
		banned bool
		err    error
		banErr error
		code   int
		next   bool
	}{
		{"invalid id", "invalid", false, false, nil, nil, http.StatusBadRequest, false},
		{"session error", boardID.String(), false, false, errors.New("failed"), nil, http.StatusInternalServerError, false},
		{"not a participant", boardID.String(), false, false, nil, nil, http.StatusForbidden, false},
		{"ban lookup error", boardID.String(), true, false, nil, errors.New("failed"), http.StatusInternalServerError, false},
		{"banned participant", boardID.String(), true, true, nil, nil, http.StatusForbidden, false},
		{"participant allowed", boardID.String(), true, false, nil, nil, http.StatusNoContent, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := sessions.NewMockSessionService(t)
			if test.param != "invalid" {
				service.EXPECT().Exists(mock.Anything, boardID, userID).Return(test.exists, test.err)
				if test.exists {
					service.EXPECT().IsParticipantBanned(mock.Anything, boardID, userID).Return(test.banned, test.banErr)
				}
			}
			server := &Server{sessions: service}
			request := handlerRequestForContext(identifiers.UserIdentifier, userID)
			routeContext := chi.NewRouteContext()
			routeContext.URLParams.Add("id", test.param)
			request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
			recorder := httptest.NewRecorder()
			nextCalled := false
			server.BoardParticipantContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(recorder, request)
			if recorder.Code != test.code || nextCalled != test.next {
				t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
			}
		})
	}
}

func TestBoardEditableContextPermissions(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	for _, test := range []struct {
		name     string
		isMod    bool
		locked   bool
		modErr   error
		boardErr error
		code     int
		next     bool
	}{
		{"moderator may edit locked board", true, true, nil, nil, http.StatusNoContent, true},
		{"participant may edit unlocked board", false, false, nil, nil, http.StatusNoContent, true},
		{"participant cannot edit locked board", false, true, nil, nil, http.StatusForbidden, false},
		{"role lookup error", false, false, errors.New("failed"), nil, http.StatusInternalServerError, false},
		{"board lookup error", false, false, nil, errors.New("failed"), http.StatusBadRequest, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			sessionService := sessions.NewMockSessionService(t)
			sessionService.EXPECT().ModeratorSessionExists(mock.Anything, boardID, userID).Return(test.isMod, test.modErr)
			boardService := boards.NewMockBoardService(t)
			if test.modErr == nil {
				boardService.EXPECT().Get(mock.Anything, boardID).Return(&boards.Board{IsLocked: test.locked}, test.boardErr)
			}
			server := &Server{sessions: sessionService, boards: boardService}
			request := handlerRequestForContext(identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
			recorder := httptest.NewRecorder()
			nextCalled := false
			server.BoardEditableContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(recorder, request)
			if recorder.Code != test.code || nextCalled != test.next {
				t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
			}
		})
	}
}

func TestBoardAuthenticatedContextRejectsAnonymous(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	for _, test := range []struct {
		name    string
		param   string
		account common.AccountType
		err     error
		code    int
		next    bool
	}{
		{"invalid board", "invalid", common.Google, nil, http.StatusBadRequest, false},
		{"user lookup error", boardID.String(), common.Google, errors.New("failed"), http.StatusInternalServerError, false},
		{"anonymous user denied", boardID.String(), common.Anonymous, nil, http.StatusForbidden, false},
		{"authenticated user allowed", boardID.String(), common.Google, nil, http.StatusNoContent, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := users.NewMockUserService(t)
			if test.param != "invalid" {
				service.EXPECT().Get(mock.Anything, userID).Return(&users.User{AccountType: test.account}, test.err)
			}
			server := &Server{users: service}
			request := handlerRequestForContext(identifiers.UserIdentifier, userID)
			routeContext := chi.NewRouteContext()
			routeContext.URLParams.Add("id", test.param)
			request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
			recorder := httptest.NewRecorder()
			nextCalled := false
			server.BoardAuthenticatedContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(recorder, request)
			if recorder.Code != test.code || nextCalled != test.next {
				t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
			}
		})
	}
}

func TestAnonymousLoginDisabledContext(t *testing.T) {
	t.Run("anonymous login disabled", func(t *testing.T) {
		for _, test := range []struct {
			disabled bool
			code     int
			next     bool
		}{{false, http.StatusNoContent, true}, {true, http.StatusForbidden, false}} {
			server := &Server{anonymousLoginDisabled: test.disabled}
			recorder := httptest.NewRecorder()
			nextCalled := false
			server.AnonymousLoginDisabledContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})).ServeHTTP(recorder, handlerRequestForContext())
			if recorder.Code != test.code || nextCalled != test.next {
				t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
			}
		}
	})
}

func TestAnonymousCustomTemplatesCreationContext(t *testing.T) {
  userID := uuid.New()
	t.Run("custom template creation", func(t *testing.T) {
		for _, test := range []struct {
			name     string
			account  common.AccountType
			allow    bool
			fetchErr error
			withID   bool
			code     int
			next     bool
		}{
			{"missing user", common.Anonymous, false, nil, false, http.StatusInternalServerError, false},
			{"lookup error", common.Anonymous, true, errors.New("failed"), true, http.StatusInternalServerError, false},
			{"anonymous denied", common.Anonymous, false, nil, true, http.StatusForbidden, false},
			{"anonymous allowed", common.Anonymous, true, nil, true, http.StatusNoContent, true},
			{"registered user allowed", common.Google, false, nil, true, http.StatusNoContent, true},
		} {
			t.Run(test.name, func(t *testing.T) {
				service := users.NewMockUserService(t)
				if test.withID {
					service.EXPECT().Get(mock.Anything, userID).Return(&users.User{AccountType: test.account}, test.fetchErr)
				}
				server := &Server{users: service, allowAnonymousCustomTemplates: test.allow}
				request := httptest.NewRequest(http.MethodPost, "/", nil)
				if test.withID {
					request = handlerRequestForContext(identifiers.UserIdentifier, userID)
				}
				recorder := httptest.NewRecorder()
				nextCalled := false
				server.AnonymousCustomTemplateCreationContext(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					nextCalled = true
					w.WriteHeader(http.StatusNoContent)
				})).ServeHTTP(recorder, request)
				if recorder.Code != test.code || nextCalled != test.next {
					t.Fatalf("status,next = %d,%t; want %d,%t", recorder.Code, nextCalled, test.code, test.next)
				}
			})
		}
	})
}

func TestIdentifierContexts(t *testing.T) {
	for _, test := range []struct {
		name       string
		param      string
		middleware func(*Server, http.Handler) http.Handler
	}{
		{"column", "column", (*Server).ColumnContext},
		{"note", "note", (*Server).NoteContext},
		{"reaction", "reaction", (*Server).ReactionContext},
		{"voting", "voting", (*Server).VotingContext},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, value := range []string{uuid.New().String(), "invalid"} {
				request := httptest.NewRequest(http.MethodGet, "/", nil)
				routeContext := chi.NewRouteContext()
				routeContext.URLParams.Add(test.param, value)
				request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
				recorder := httptest.NewRecorder()
				nextCalled := false
				test.middleware(&Server{}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					nextCalled = true
					w.WriteHeader(http.StatusNoContent)
				})).ServeHTTP(recorder, request)
				if value == "invalid" && (recorder.Code != http.StatusBadRequest || nextCalled) {
					t.Fatalf("invalid id: status,next = %d,%t", recorder.Code, nextCalled)
				}
				if value != "invalid" && (recorder.Code != http.StatusNoContent || !nextCalled) {
					t.Fatalf("valid id: status,next = %d,%t", recorder.Code, nextCalled)
				}
			}
		})
	}
}

func TestRateLimiters(t *testing.T) {
	for _, test := range []struct {
		name   string
		limit  func(*Server, http.Handler) http.Handler
		server *Server
	}{
		{"join board", (*Server).JoinBoardRateLimiter, &Server{joinBoardRateLimit: 1}},
		{"board templates", (*Server).BoardTemplateRateLimiter, &Server{templateRateLimit: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := test.limit(test.server, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))
			for i, expected := range []int{http.StatusNoContent, http.StatusTooManyRequests} {
				request := httptest.NewRequest(http.MethodGet, "/", nil)
				request.RemoteAddr = "192.0.2.10:1234"
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, request)
				if recorder.Code != expected {
					t.Fatalf("request %d status = %d, want %d", i+1, recorder.Code, expected)
				}
			}
		})
	}
}

func handlerRequestForContext(contextValues ...any) *http.Request {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request = logger.InitTestLoggerRequest(request)
	ctx := request.Context()
	for i := 0; i < len(contextValues); i += 2 {
		ctx = context.WithValue(ctx, contextValues[i], contextValues[i+1])
	}
	return request.WithContext(ctx)
}
