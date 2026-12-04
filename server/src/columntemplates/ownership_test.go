package columntemplates

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
)

type inaccessibleTemplate struct {
	name    string
	creator *uuid.UUID
	err     error
}

// inaccessibleTemplates are board templates the requesting user must not reach through the column routes,
// described by what the database reports as their creator.
func inaccessibleTemplates() []inaccessibleTemplate {
	return []inaccessibleTemplate{
		{name: "template of another user", creator: new(uuid.New())},
		{name: "instance template without creator", creator: nil},
		{name: "template does not exist", err: sql.ErrNoRows},
	}
}

func TestColumnTemplateService_RejectsColumnsOfTemplatesNotOwnedByUser(t *testing.T) {
	user := uuid.New()
	board := uuid.New()
	column := uuid.New()

	operations := []struct {
		name string
		call func(service ColumnTemplateService) error
	}{
		{name: "create", call: func(s ColumnTemplateService) error {
			_, err := s.Create(context.Background(), ColumnTemplateRequest{BoardTemplate: board, User: user, Name: "Column", Color: common.ColorGoalGreen})
			return err
		}},
		{name: "get", call: func(s ColumnTemplateService) error {
			_, err := s.Get(context.Background(), board, column, user)
			return err
		}},
		{name: "get all", call: func(s ColumnTemplateService) error {
			_, err := s.GetAll(context.Background(), board, user)
			return err
		}},
		{name: "update", call: func(s ColumnTemplateService) error {
			_, err := s.Update(context.Background(), ColumnTemplateUpdateRequest{ID: column, BoardTemplate: board, User: user, Name: "Column", Color: common.ColorGoalGreen})
			return err
		}},
		{name: "delete", call: func(s ColumnTemplateService) error {
			return s.Delete(context.Background(), board, column, user)
		}},
	}

	for _, op := range operations {
		for _, tc := range inaccessibleTemplates() {
			t.Run(op.name+" on "+tc.name, func(t *testing.T) {
				// only the ownership lookup is expected; any read or write of columns fails the test
				db := NewMockColumnTemplateDatabase(t)
				db.EXPECT().GetBoardTemplateCreator(mock.Anything, board).Return(tc.creator, tc.err)

				err := op.call(NewColumnTemplateService(db))

				assert.Error(t, err)
				assert.Equal(t, common.NotFoundError, MapColumnTemplateError(err))
			})
		}
	}
}

func TestColumnTemplateService_OwnershipLookupFailure_IsInternalError(t *testing.T) {
	user := uuid.New()
	board := uuid.New()
	db := NewMockColumnTemplateDatabase(t)
	db.EXPECT().GetBoardTemplateCreator(mock.Anything, board).Return(nil, errors.New("connection lost"))

	_, err := NewColumnTemplateService(db).GetAll(context.Background(), board, user)

	assert.Equal(t, common.InternalServerError, MapColumnTemplateError(err))
}

func TestApiUpdateColumnTemplate_NotFound(t *testing.T) {
	boardID, columnID := uuid.New(), uuid.New()
	service := NewMockColumnTemplateService(t)
	service.EXPECT().Update(mock.Anything, mock.Anything).Return(nil, CreateColumnTemplateError(NotFound, "no column template found", sql.ErrNoRows))
	api := NewColumnTemplateApi(service)

	body, _ := json.Marshal(ColumnTemplateUpdateRequest{Name: "Column", Color: common.ColorGoalGreen})
	response := httptest.NewRecorder()
	request := technical_helper.NewTestRequestBuilder(http.MethodPut, "/", bytes.NewReader(body)).
		AddToContext(identifiers.BoardTemplateIdentifier, boardID).
		AddToContext(identifiers.ColumnTemplateIdentifier, columnID).
		AddToContext(identifiers.UserIdentifier, templateOwner)

	api.UpdateColumnTemplate(response, request.Request())

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestApiDeleteColumnTemplate_NotFound(t *testing.T) {
	boardID, columnID := uuid.New(), uuid.New()
	service := NewMockColumnTemplateService(t)
	service.EXPECT().Delete(mock.Anything, boardID, columnID, templateOwner).Return(CreateColumnTemplateError(NotFound, "no column template found", sql.ErrNoRows))
	api := NewColumnTemplateApi(service)

	response := httptest.NewRecorder()
	request := technical_helper.NewTestRequestBuilder(http.MethodDelete, "/", nil).
		AddToContext(identifiers.BoardTemplateIdentifier, boardID).
		AddToContext(identifiers.ColumnTemplateIdentifier, columnID).
		AddToContext(identifiers.UserIdentifier, templateOwner)

	api.DeleteColumnTemplate(response, request.Request())

	assert.Equal(t, http.StatusNotFound, response.Code)
}

// newColumnRoutesForUser wires the real column template router, API and service on top of a mocked database,
// mounted like the server does under /templates/{id}/columns, for requests by the given user.
func newColumnRoutesForUser(db ColumnTemplateDatabase, user uuid.UUID) http.Handler {
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// clients send JSON bodies with this content type, which the request decoding relies on
			r.Header.Set("Content-Type", "application/json")
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identifiers.UserIdentifier, user)))
		})
	})
	boardTemplateContext := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				http.Error(w, "invalid id", http.StatusBadRequest)
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identifiers.BoardTemplateIdentifier, id)))
		})
	}
	routes := NewColumnTemplateRouter(NewColumnTemplateApi(NewColumnTemplateService(db))).RegisterRoutes()
	router.With(boardTemplateContext).Mount("/templates/{id}/columns", routes)
	return router
}

func TestColumnRoutes_UserCannotReachColumnsOfForeignOrInstanceTemplates(t *testing.T) {
	user := uuid.New()
	board := uuid.New()
	column := uuid.New()
	columnBody := `{"name":"Hijacked","description":"","color":"goal-green","visible":true,"index":0}`

	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/templates/" + board.String() + "/columns", ""},
		{http.MethodPost, "/templates/" + board.String() + "/columns", columnBody},
		{http.MethodGet, "/templates/" + board.String() + "/columns/" + column.String(), ""},
		{http.MethodPut, "/templates/" + board.String() + "/columns/" + column.String(), columnBody},
		{http.MethodDelete, "/templates/" + board.String() + "/columns/" + column.String(), ""},
	}

	for _, req := range requests {
		for _, tc := range inaccessibleTemplates() {
			t.Run(req.method+" "+req.path+" on "+tc.name, func(t *testing.T) {
				db := NewMockColumnTemplateDatabase(t)
				db.EXPECT().GetBoardTemplateCreator(mock.Anything, board).Return(tc.creator, tc.err)
				handler := newColumnRoutesForUser(db, user)

				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest(req.method, req.path, bytes.NewBufferString(req.body)))

				assert.Equal(t, http.StatusNotFound, response.Code)
				assert.NotContains(t, response.Body.String(), "Hijacked")
			})
		}
	}
}

func TestColumnRoutes_OwnerCanReadAndChangeColumnsOfOwnTemplate(t *testing.T) {
	user := uuid.New()
	board := uuid.New()
	column := uuid.New()
	stored := DatabaseColumnTemplate{ID: column, BoardTemplate: board, Name: "Went well", Color: common.ColorGoalGreen, Visible: true}
	columnPath := "/templates/" + board.String() + "/columns/" + column.String()

	t.Run("list columns", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, user)
		db.EXPECT().GetAll(mock.Anything, board).Return([]DatabaseColumnTemplate{stored}, nil)

		response := httptest.NewRecorder()
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/templates/"+board.String()+"/columns", nil))

		assert.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), column.String())
	})

	t.Run("get column", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, user)
		db.EXPECT().Get(mock.Anything, board, column).Return(stored, nil)

		response := httptest.NewRecorder()
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodGet, columnPath, nil))

		assert.Equal(t, http.StatusOK, response.Code)
	})

	t.Run("update column", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, user)
		db.EXPECT().Update(mock.Anything, mock.MatchedBy(func(u DatabaseColumnTemplateUpdate) bool {
			return u.ID == column && u.BoardTemplate == board && u.Name == "Renamed"
		})).Return(stored, nil)

		response := httptest.NewRecorder()
		body := bytes.NewBufferString(`{"name":"Renamed","description":"","color":"goal-green","visible":true,"index":0}`)
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodPut, columnPath, body))

		assert.Equal(t, http.StatusOK, response.Code)
	})

	t.Run("delete column", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, user)
		db.EXPECT().Delete(mock.Anything, board, column).Return(nil)

		response := httptest.NewRecorder()
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, columnPath, nil))

		assert.Equal(t, http.StatusNoContent, response.Code)
	})
}

func TestColumnRoutes_ColumnOfAnotherTemplateCannotBeChangedThroughOwnTemplate(t *testing.T) {
	user := uuid.New()
	ownBoard := uuid.New()
	foreignColumn := uuid.New()
	path := "/templates/" + ownBoard.String() + "/columns/" + foreignColumn.String()

	t.Run("update", func(t *testing.T) {
		// the database only changes a column within the board template given in the call
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, ownBoard, user)
		db.EXPECT().Update(mock.Anything, mock.MatchedBy(func(u DatabaseColumnTemplateUpdate) bool {
			return u.ID == foreignColumn && u.BoardTemplate == ownBoard
		})).Return(DatabaseColumnTemplate{}, sql.ErrNoRows)

		response := httptest.NewRecorder()
		body := bytes.NewBufferString(`{"name":"Hijacked","description":"","color":"goal-green","visible":true,"index":0}`)
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodPut, path, body))

		assert.Equal(t, http.StatusNotFound, response.Code)
		assert.NotContains(t, response.Body.String(), "Hijacked")
	})

	t.Run("delete", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, ownBoard, user)
		db.EXPECT().Delete(mock.Anything, ownBoard, foreignColumn).Return(sql.ErrNoRows)

		response := httptest.NewRecorder()
		newColumnRoutesForUser(db, user).ServeHTTP(response, httptest.NewRequest(http.MethodDelete, path, nil))

		assert.Equal(t, http.StatusNotFound, response.Code)
	})
}

func TestColumnTemplateService_ColumnNotInTemplate_IsNotFound(t *testing.T) {
	board := uuid.New()
	column := uuid.New()

	t.Run("update", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, templateOwner)
		db.EXPECT().Update(mock.Anything, mock.MatchedBy(func(u DatabaseColumnTemplateUpdate) bool {
			return u.ID == column && u.BoardTemplate == board
		})).Return(DatabaseColumnTemplate{}, sql.ErrNoRows)

		updated, err := NewColumnTemplateService(db).Update(context.Background(), ColumnTemplateUpdateRequest{ID: column, BoardTemplate: board, User: templateOwner, Name: "Column", Color: common.ColorGoalGreen})

		assert.Nil(t, updated)
		assert.Equal(t, common.NotFoundError, MapColumnTemplateError(err))
	})

	t.Run("delete", func(t *testing.T) {
		db := NewMockColumnTemplateDatabase(t)
		expectTemplateOwnedBy(db, board, templateOwner)
		db.EXPECT().Delete(mock.Anything, board, column).Return(sql.ErrNoRows)

		err := NewColumnTemplateService(db).Delete(context.Background(), board, column, templateOwner)

		assert.Equal(t, common.NotFoundError, MapColumnTemplateError(err))
	})
}
