package users

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/technical_helper"
)

func TestApiIsAccountOwner(t *testing.T) {
	userId := uuid.New()

	mockUserService := NewMockUserService(t)
	mockSessionService := sessions.NewMockSessionService(t)
	userApi := NewUserApi(mockUserService, mockSessionService, true, true)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodDelete, fmt.Sprintf("/%s", userId), nil).
		AddToContext(identifiers.UserIdentifier, userId)

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("user", userId.String())
	req.AddToContext(chi.RouteCtxKey, rctx)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	userApi.IsAccountOwner(next).ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestApiIsAccountOwner_differentIds(t *testing.T) {
	userId := uuid.New()
	requestId := uuid.New()

	mockUserService := NewMockUserService(t)
	mockSessionService := sessions.NewMockSessionService(t)
	userApi := NewUserApi(mockUserService, mockSessionService, true, true)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodDelete, fmt.Sprintf("/%s", requestId), nil).
		AddToContext(identifiers.UserIdentifier, userId)

	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("user", requestId.String())
	req.AddToContext(chi.RouteCtxKey, rctx)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	userApi.IsAccountOwner(next).ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}
