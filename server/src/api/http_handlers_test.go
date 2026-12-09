package api

import (
  "context"
  "errors"
  "net/http"
  "net/http/httptest"
  "strings"
  "testing"

  "uuid"

  "github.com/go-chi/chi/v5"
  "github.com/stretchr/testify/mock"
  "scrumlr.io/server/boardreactions"
  "scrumlr.io/server/identifiers"
  "scrumlr.io/server/logger"
  "scrumlr.io/server/notes"
  "scrumlr.io/server/reactions"
  "scrumlr.io/server/sessionrequests"
  "scrumlr.io/server/votings"
)

func handlerRequest(method, target, body string, contextValues ...any) *http.Request {
  request := httptest.NewRequest(method, target, strings.NewReader(body))
  request.Header.Set("Content-Type", "application/json")
  request = logger.InitTestLoggerRequest(request)
  ctx := request.Context()
  for i := 0; i < len(contextValues); i += 2 {
    ctx = context.WithValue(ctx, contextValues[i], contextValues[i+1])
  }
  return request.WithContext(ctx)
}

func TestReactionHandlers(t *testing.T) {
  boardID, userID, reactionID := uuid.New(), uuid.New(), uuid.New()

  t.Run("get reaction", func(t *testing.T) {
    for _, test := range []struct {
      name string
      err  error
      code int
    }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
      t.Run(test.name, func(t *testing.T) {
        service := reactions.NewMockReactionService(t)
        service.EXPECT().Get(mock.Anything, reactionID).Return(&reactions.Reaction{ID: reactionID}, test.err)
        server := &Server{reactions: service}
        request := handlerRequest(http.MethodGet, "/", "", identifiers.ReactionIdentifier, reactionID)
        recorder := httptest.NewRecorder()
        server.getReaction(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })

  t.Run("get reactions", func(t *testing.T) {
    for _, test := range []struct {
      name string
      err  error
      code int
    }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
      t.Run(test.name, func(t *testing.T) {
        service := reactions.NewMockReactionService(t)
        service.EXPECT().GetAll(mock.Anything, boardID).Return([]*reactions.Reaction{}, test.err)
        server := &Server{reactions: service}
        request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID)
        recorder := httptest.NewRecorder()
        server.getReactions(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })

  t.Run("create reaction", func(t *testing.T) {
    t.Run("invalid body", func(t *testing.T) {
      service := reactions.NewMockReactionService(t)
      server := &Server{reactions: service}
      request := handlerRequest(http.MethodPost, "/", "{", identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
      recorder := httptest.NewRecorder()
      server.createReaction(recorder, request)
      if recorder.Code != http.StatusBadRequest {
        t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
      }
    })
    t.Run("service result", func(t *testing.T) {
      for _, test := range []struct {
        name string
        err  error
        code int
      }{{"success", nil, http.StatusCreated}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
        t.Run(test.name, func(t *testing.T) {
          service := reactions.NewMockReactionService(t)
          service.EXPECT().Create(mock.Anything, reactions.ReactionCreateRequest{
            Board: boardID, User: userID, Note: reactionID, ReactionType: "HEART",
          }).Return(&reactions.Reaction{ID: reactionID}, test.err)
          server := &Server{reactions: service}
          request := handlerRequest(http.MethodPost, "/", `{"note":"`+reactionID.String()+`","reactionType":"HEART"}`,
            identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
          recorder := httptest.NewRecorder()
          server.createReaction(recorder, request)
          if recorder.Code != test.code {
            t.Fatalf("status = %d, want %d", recorder.Code, test.code)
          }
        })
      }
    })
  })

  t.Run("remove reaction", func(t *testing.T) {
    for _, test := range []struct {
      name string
      err  error
      code int
    }{{"success", nil, http.StatusNoContent}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
      t.Run(test.name, func(t *testing.T) {
        service := reactions.NewMockReactionService(t)
        service.EXPECT().Delete(mock.Anything, boardID, userID, reactionID).Return(test.err)
        server := &Server{reactions: service}
        request := handlerRequest(http.MethodDelete, "/", "", identifiers.BoardIdentifier, boardID,
          identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID)
        recorder := httptest.NewRecorder()
        server.removeReaction(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })

  t.Run("update reaction", func(t *testing.T) {
    t.Run("invalid body", func(t *testing.T) {
      server := &Server{reactions: reactions.NewMockReactionService(t)}
      request := handlerRequest(http.MethodPut, "/", "{", identifiers.BoardIdentifier, boardID,
        identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID)
      recorder := httptest.NewRecorder()
      server.updateReaction(recorder, request)
      if recorder.Code != http.StatusBadRequest {
        t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
      }
    })
    for _, test := range []struct {
      name string
      err  error
      code int
    }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
      t.Run(test.name, func(t *testing.T) {
        service := reactions.NewMockReactionService(t)
        body := reactions.ReactionUpdateTypeRequest{ReactionType: "HEART"}
        service.EXPECT().Update(mock.Anything, boardID, userID, reactionID, body).Return(&reactions.Reaction{ID: reactionID}, test.err)
        server := &Server{reactions: service}
        request := handlerRequest(http.MethodPut, "/", `{"reactionType":"HEART"}`, identifiers.BoardIdentifier, boardID,
          identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID)
        recorder := httptest.NewRecorder()
        server.updateReaction(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })
}

func TestBoardReactionHandler(t *testing.T) {
  boardID, userID := uuid.New(), uuid.New()
  service := &boardReactionRecorder{}
  server := &Server{boardReactions: service}

  request := handlerRequest(http.MethodPost, "/", `{"reactionType":"tada"}`,
    identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
  recorder := httptest.NewRecorder()
  server.createBoardReaction(recorder, request)

  if recorder.Code != http.StatusCreated {
    t.Fatalf("status = %d, want %d", recorder.Code, http.StatusCreated)
  }
  if service.board != boardID || service.body.User != userID {
    t.Fatalf("unexpected create request: board=%s user=%s", service.board, service.body.User)
  }
}

func TestBoardReactionHandlerRejectsInvalidBody(t *testing.T) {
  server := &Server{boardReactions: &boardReactionRecorder{}}
  request := handlerRequest(http.MethodPost, "/", "{",
    identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New())
  recorder := httptest.NewRecorder()
  server.createBoardReaction(recorder, request)

  if recorder.Code != http.StatusBadRequest {
    t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
  }
}

type boardReactionRecorder struct {
  board uuid.UUID
  body  boardreactions.BoardReactionCreateRequest
}

func (recorder *boardReactionRecorder) Create(_ context.Context, board uuid.UUID, body boardreactions.BoardReactionCreateRequest) {
  recorder.board = board
  recorder.body = body
}

func TestSessionRequestAndCollectionHandlers(t *testing.T) {
  boardID, userID := uuid.New(), uuid.New()

  t.Run("get one", func(t *testing.T) {
    for _, test := range []struct {
      name     string
      param    string
      caller   uuid.UUID
      err      error
      expected int
    }{
      {"success", userID.String(), userID, nil, http.StatusOK},
      {"malformed user id", "invalid", userID, nil, http.StatusInternalServerError},
      {"another user's request", uuid.New().String(), userID, nil, http.StatusForbidden},
      {"service error", userID.String(), userID, errors.New("failed"), http.StatusInternalServerError},
    } {
      t.Run(test.name, func(t *testing.T) {
        service := sessionrequests.NewMockSessionRequestService(t)
        if test.param == userID.String() {
          service.EXPECT().Get(mock.Anything, boardID, userID).Return(&sessionrequests.BoardSessionRequest{}, test.err)
        }
        server := &Server{sessionRequests: service}
        request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, test.caller)
        routeContext := chi.NewRouteContext()
        routeContext.URLParams.Add("user", test.param)
        request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
        recorder := httptest.NewRecorder()
        server.getBoardSessionRequest(recorder, request)
        if recorder.Code != test.expected {
          t.Fatalf("status = %d, want %d", recorder.Code, test.expected)
        }
      })
    }
  })

  t.Run("collection handlers", func(t *testing.T) {
    boardID, userID := uuid.New(), uuid.New()

    t.Run("get notes", func(t *testing.T) {
      for _, test := range []struct {
        name string
        err  error
        code int
      }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
        t.Run(test.name, func(t *testing.T) {
          service := notes.NewMockNotesService(t)
          service.EXPECT().GetAll(mock.Anything, boardID).Return([]*notes.Note{}, test.err)
          server := &Server{notes: service}
          request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID)
          recorder := httptest.NewRecorder()
          server.getNotes(recorder, request)
          if recorder.Code != test.code {
            t.Fatalf("status = %d, want %d", recorder.Code, test.code)
          }
        })
      }
    })

    t.Run("get votes", func(t *testing.T) {
      t.Run("invalid filter", func(t *testing.T) {
        server := &Server{votings: votings.NewMockVotingService(t)}
        request := handlerRequest(http.MethodGet, "/?voting=invalid", "", identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
        recorder := httptest.NewRecorder()
        server.getVotes(recorder, request)
        if recorder.Code != http.StatusBadRequest {
          t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
        }
      })
      t.Run("service result", func(t *testing.T) {
        votingID, noteID := uuid.New(), uuid.New()
        for _, test := range []struct {
          name string
          url  string
          err  error
          code int
        }{
          {"success with filters", "/?voting=" + votingID.String() + "&note=" + noteID.String(), nil, http.StatusOK},
          {"service error", "/", errors.New("failed"), http.StatusInternalServerError},
        } {
          t.Run(test.name, func(t *testing.T) {
            service := votings.NewMockVotingService(t)
            service.EXPECT().GetVotes(mock.Anything, boardID, mock.MatchedBy(func(filter votings.VoteFilter) bool {
              if filter.User == nil || *filter.User != userID {
                return false
              }
              if test.url == "/" {
                return filter.Voting == nil && filter.Note == nil
              }
              return filter.Voting != nil && *filter.Voting == votingID && filter.Note != nil && *filter.Note == noteID
            })).Return([]*votings.Vote{}, test.err)
            server := &Server{votings: service}
            request := handlerRequest(http.MethodGet, test.url, "", identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID)
            recorder := httptest.NewRecorder()
            server.getVotes(recorder, request)
            if recorder.Code != test.code {
              t.Fatalf("status = %d, want %d", recorder.Code, test.code)
            }
          })
        }
      })
    })

    t.Run("get votings", func(t *testing.T) {
      for _, test := range []struct {
        name string
        err  error
        code int
      }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
        t.Run(test.name, func(t *testing.T) {
          service := votings.NewMockVotingService(t)
          service.EXPECT().GetAll(mock.Anything, boardID).Return([]*votings.Voting{}, test.err)
          server := &Server{votings: service}
          request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID)
          recorder := httptest.NewRecorder()
          server.getVotings(recorder, request)
          if recorder.Code != test.code {
            t.Fatalf("status = %d, want %d", recorder.Code, test.code)
          }
        })
      }
    })
  })

  t.Run("get all", func(t *testing.T) {
    for _, test := range []struct {
      name string
      err  error
      code int
    }{{"success", nil, http.StatusOK}, {"service error", errors.New("failed"), http.StatusInternalServerError}} {
      t.Run(test.name, func(t *testing.T) {
        service := sessionrequests.NewMockSessionRequestService(t)
        service.EXPECT().GetAll(mock.Anything, boardID, "PENDING").Return([]*sessionrequests.BoardSessionRequest{}, test.err)
        server := &Server{sessionRequests: service}
        request := handlerRequest(http.MethodGet, "/?status=PENDING", "", identifiers.BoardIdentifier, boardID)
        recorder := httptest.NewRecorder()
        server.getBoardSessionRequests(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })

  t.Run("update", func(t *testing.T) {
    for _, test := range []struct {
      name  string
      param string
      body  string
      err   error
      code  int
    }{
      {"success", userID.String(), `{"status":"ACCEPTED"}`, nil, http.StatusOK},
      {"invalid user id", "invalid", `{"status":"ACCEPTED"}`, nil, http.StatusBadRequest},
      {"invalid body", userID.String(), "{", nil, http.StatusBadRequest},
      {"service error", userID.String(), `{"status":"ACCEPTED"}`, errors.New("failed"), http.StatusInternalServerError},
    } {
      t.Run(test.name, func(t *testing.T) {
        service := sessionrequests.NewMockSessionRequestService(t)
        if test.param == userID.String() && test.body != "{" {
          service.EXPECT().Update(mock.Anything, sessionrequests.BoardSessionRequestUpdate{
            Board: boardID, User: userID, Status: "ACCEPTED",
          }).Return(&sessionrequests.BoardSessionRequest{}, test.err)
        }
        server := &Server{sessionRequests: service}
        request := handlerRequest(http.MethodPut, "/", test.body, identifiers.BoardIdentifier, boardID)
        routeContext := chi.NewRouteContext()
        routeContext.URLParams.Add("user", test.param)
        request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
        recorder := httptest.NewRecorder()
        server.updateBoardSessionRequest(recorder, request)
        if recorder.Code != test.code {
          t.Fatalf("status = %d, want %d", recorder.Code, test.code)
        }
      })
    }
  })
}

