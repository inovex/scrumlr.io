package boardtemplates

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
)

type inaccessibleTemplate struct {
	name    string
	creator *uuid.UUID
	err     error
}

// inaccessibleTemplates are board templates a user must not reach through /templates/{id},
// described by what the database returns for the id.
func inaccessibleTemplates() []inaccessibleTemplate {
	return []inaccessibleTemplate{
		{name: "template of another user", creator: new(uuid.New())},
		{name: "instance template without creator", creator: nil},
		{name: "template does not exist", err: sql.ErrNoRows},
	}
}

func storedTemplate(id uuid.UUID, creator *uuid.UUID) DatabaseBoardTemplate {
	return DatabaseBoardTemplate{ID: id, Creator: creator, Name: new("Secret retro"), Description: new("Not for you"), Favourite: new(false)}
}

func TestBoardTemplateService_RejectsTemplatesNotOwnedByUser(t *testing.T) {
	user := uuid.New()
	id := uuid.New()

	operations := []struct {
		name string
		call func(service BoardTemplateService) error
	}{
		{name: "get", call: func(s BoardTemplateService) error {
			_, err := s.Get(context.Background(), id, user)
			return err
		}},
		{name: "update", call: func(s BoardTemplateService) error {
			_, err := s.Update(context.Background(), BoardTemplateUpdateRequest{ID: id, User: user, Name: new("Hijacked")})
			return err
		}},
		{name: "delete", call: func(s BoardTemplateService) error {
			return s.Delete(context.Background(), id, user)
		}},
	}

	for _, op := range operations {
		for _, tc := range inaccessibleTemplates() {
			t.Run(op.name+" on "+tc.name, func(t *testing.T) {
				// only reading the template is expected; an Update or Delete call fails the test
				db := NewMockBoardTemplateDatabase(t)
				db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, tc.creator), tc.err)
				clock := timeprovider.NewMockTimeProvider(t)
				clock.EXPECT().Now().Return(time.Now()).Maybe()

				err := op.call(NewBoardTemplateService(db, columntemplates.NewMockColumnTemplateService(t), clock))

				assert.Error(t, err)
				assert.Equal(t, common.NotFoundError, MapBoardTemplateError(err))
			})
		}
	}
}

func TestBoardTemplateService_GetOwnTemplate_ReturnsIt(t *testing.T) {
	user := uuid.New()
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, &user), nil)

	template, err := NewBoardTemplateService(db, columntemplates.NewMockColumnTemplateService(t), timeprovider.NewMockTimeProvider(t)).Get(context.Background(), id, user)

	assert.NoError(t, err)
	assert.Equal(t, id, template.ID)
	assert.Equal(t, &user, template.Creator)
}

func TestBoardTemplateService_DeleteOwnTemplate_DeletesIt(t *testing.T) {
	user := uuid.New()
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, &user), nil)
	db.EXPECT().Delete(mock.Anything, id).Return(nil)

	err := NewBoardTemplateService(db, columntemplates.NewMockColumnTemplateService(t), timeprovider.NewMockTimeProvider(t)).Delete(context.Background(), id, user)

	assert.NoError(t, err)
}

func TestApiDeleteBoardTemplate_NotFound(t *testing.T) {
	templateID := uuid.New()
	userID := uuid.New()
	service := NewMockBoardTemplateService(t)
	service.EXPECT().Delete(mock.Anything, templateID, userID).Return(CreateBoardTemplateError(NotFound, "no board template found", sql.ErrNoRows))
	api := NewBoardTemplateApi(service)

	response := httptest.NewRecorder()
	request := technical_helper.NewTestRequestBuilder(http.MethodDelete, "/"+templateID.String(), nil).
		AddToContext(identifiers.BoardTemplateIdentifier, templateID).
		AddToContext(identifiers.UserIdentifier, userID)

	api.DeleteBoardTemplate(response, request.Request())

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestApiUpdateBoardTemplate_NotFound(t *testing.T) {
	templateID := uuid.New()
	userID := uuid.New()
	service := NewMockBoardTemplateService(t)
	service.EXPECT().Update(mock.Anything, BoardTemplateUpdateRequest{ID: templateID, User: userID}).Return(nil, CreateBoardTemplateError(NotFound, "no board template found", sql.ErrNoRows))
	api := NewBoardTemplateApi(service)

	response := httptest.NewRecorder()
	request := technical_helper.NewTestRequestBuilder(http.MethodPut, "/"+templateID.String(), bytes.NewBufferString("{}")).
		AddToContext(identifiers.BoardTemplateIdentifier, templateID).
		AddToContext(identifiers.UserIdentifier, userID)

	api.UpdateBoardTemplate(response, request.Request())

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestMapBoardTemplateError_BadRequest(t *testing.T) {
	err := MapBoardTemplateError(CreateBoardTemplateError(BadRequest, "name must not be empty", errors.New("validation")))

	var apiErr *common.APIError
	assert.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
}

// newTemplateRoutesForUser wires the real template router, API and service on top of a mocked database,
// mounted like the server does under /templates, for requests by the given user.
func newTemplateRoutesForUser(t *testing.T, db BoardTemplateDatabase, user uuid.UUID) http.Handler {
	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().Now().Return(time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)).Maybe()
	service := NewBoardTemplateService(db, columntemplates.NewMockColumnTemplateService(t), clock)

	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// clients send JSON bodies with this content type, which the request decoding relies on
			r.Header.Set("Content-Type", "application/json")
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identifiers.UserIdentifier, user)))
		})
	})
	router.Mount("/templates", NewBoardTemplateRouter(NewBoardTemplateApi(service)).RegisterRoutes())
	return router
}

func TestTemplateRoutes_UserCannotReachForeignOrInstanceTemplates(t *testing.T) {
	user := uuid.New()
	id := uuid.New()
	path := "/templates/" + id.String()

	requests := []struct {
		method string
		body   string
	}{
		{http.MethodGet, ""},
		{http.MethodPut, `{"name":"Hijacked","description":"changed","favourite":true}`},
		{http.MethodDelete, ""},
	}

	for _, req := range requests {
		for _, tc := range inaccessibleTemplates() {
			t.Run(req.method+" on "+tc.name, func(t *testing.T) {
				// Update and Delete on the database are not expected and fail the test if called
				db := NewMockBoardTemplateDatabase(t)
				db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, tc.creator), tc.err)

				response := httptest.NewRecorder()
				newTemplateRoutesForUser(t, db, user).ServeHTTP(response, httptest.NewRequest(req.method, path, bytes.NewBufferString(req.body)))

				assert.Equal(t, http.StatusNotFound, response.Code)
				assert.NotContains(t, response.Body.String(), "Secret retro")
			})
		}
	}
}

func TestTemplateRoutes_OwnerCanReadUpdateAndDeleteOwnTemplate(t *testing.T) {
	user := uuid.New()
	id := uuid.New()
	path := "/templates/" + id.String()

	t.Run("get", func(t *testing.T) {
		db := NewMockBoardTemplateDatabase(t)
		db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, &user), nil)

		response := httptest.NewRecorder()
		newTemplateRoutesForUser(t, db, user).ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))

		assert.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "Secret retro")
	})

	t.Run("update", func(t *testing.T) {
		db := NewMockBoardTemplateDatabase(t)
		db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, &user), nil)
		db.EXPECT().Update(mock.Anything, mock.MatchedBy(func(u DatabaseBoardTemplateUpdate) bool {
			return u.ID == id && u.Name != nil && *u.Name == "Renamed"
		})).Return(DatabaseBoardTemplate{ID: id, Creator: &user, Name: new("Renamed")}, nil)

		response := httptest.NewRecorder()
		newTemplateRoutesForUser(t, db, user).ServeHTTP(response, httptest.NewRequest(http.MethodPut, path, bytes.NewBufferString(`{"name":"Renamed"}`)))

		assert.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "Renamed")
	})

	t.Run("delete", func(t *testing.T) {
		db := NewMockBoardTemplateDatabase(t)
		db.EXPECT().Get(mock.Anything, id).Return(storedTemplate(id, &user), nil)
		db.EXPECT().Delete(mock.Anything, id).Return(nil)

		response := httptest.NewRecorder()
		newTemplateRoutesForUser(t, db, user).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, path, nil))

		assert.Equal(t, http.StatusNoContent, response.Code)
	})
}
