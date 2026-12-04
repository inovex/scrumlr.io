package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func serveAuditLog(service Service, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	NewRouter(NewAPI(service)).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func decodeObject(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body), rr.Body.String())
	return body
}

func requireAuditError(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, rr.Code, rr.Body.String())
	body := decodeObject(t, rr)
	assert.Equal(t, code, body["code"])
	assert.NotEmpty(t, body["status"])
	assert.NotEmpty(t, body["error"])
}

// expectList captures the query the API passes to the service.
func expectList(service *MockService, page Page) *ListQuery {
	var got ListQuery
	service.EXPECT().List(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, q ListQuery) (Page, error) {
			got = q
			return page, nil
		}).Once()
	return &got
}

func emptyPage() Page {
	return Page{Entries: []EntryResponse{}, RetentionDays: 365}
}

// --- GET / ---

func TestAuditLogAPI_ListWithoutParametersUsesDefaults(t *testing.T) {
	service := NewMockService(t)
	got := expectList(service, emptyPage())

	rr := serveAuditLog(service, "/")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, DefaultLimit, got.Limit)
	assert.Equal(t, 50, got.Limit)
	assert.Nil(t, got.After)
	assert.Equal(t, Filter{}, got.Filter)
}

func TestAuditLogAPI_EmptyLogMatchesContract(t *testing.T) {
	service := NewMockService(t)
	expectList(service, emptyPage())

	rr := serveAuditLog(service, "/")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.JSONEq(t, `{"entries":[],"nextCursor":null,"retentionDays":365}`, rr.Body.String())
}

func TestAuditLogAPI_ListMatchesContract(t *testing.T) {
	actor := uuid.New()
	entryID := uuid.New()
	target := uuid.New()
	occurredAt := time.Date(2026, time.December, 4, 9, 30, 0, 0, time.UTC)
	next := "bmV4dA"
	page := Page{
		Entries: []EntryResponse{
			{
				ID:         entryID,
				OccurredAt: occurredAt,
				Actor:      ActorResponse{Type: ActorTypeAdmin, ID: &actor, Label: new("Ada")},
				Action:     ActionAdminGranted,
				Target:     &TargetResponse{Type: TargetTypeUser, ID: target.String(), Label: nil},
				Outcome:    OutcomeSuccess,
				Details:    json.RawMessage(`{}`),
			},
			{
				ID:         uuid.New(),
				OccurredAt: occurredAt.Add(-time.Minute),
				Actor:      ActorResponse{Type: ActorTypeCLI, Label: new(CLIActorLabel)},
				Action:     ActionAccessDenied,
				Outcome:    OutcomeDenied,
				Details:    json.RawMessage(`{"method":"GET","route":"/admin/settings"}`),
			},
		},
		NextCursor:    &next,
		RetentionDays: 400,
	}
	service := NewMockService(t)
	expectList(service, page)

	rr := serveAuditLog(service, "/")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeObject(t, rr)
	assert.Equal(t, next, body["nextCursor"])
	assert.Equal(t, float64(400), body["retentionDays"])
	entries := body["entries"].([]any)
	require.Len(t, entries, 2)
	assert.Equal(t, map[string]any{
		"id":         entryID.String(),
		"occurredAt": "2026-12-04T09:30:00Z",
		"actor":      map[string]any{"type": "ADMIN", "id": actor.String(), "label": "Ada"},
		"action":     "admin.granted",
		"target":     map[string]any{"type": "USER", "id": target.String(), "label": nil},
		"outcome":    "SUCCESS",
		"reasonCode": nil,
		"ticketRef":  nil,
		"details":    map[string]any{},
	}, entries[0])
	second := entries[1].(map[string]any)
	assert.Nil(t, second["target"])
	assert.Equal(t, "DENIED", second["outcome"])
	assert.Equal(t, map[string]any{"type": "CLI", "id": nil, "label": "Server CLI"}, second["actor"])
}

func TestAuditLogAPI_LimitWithinBoundsIsPassedOn(t *testing.T) {
	for _, limit := range []int{1, 200} {
		service := NewMockService(t)
		got := expectList(service, emptyPage())

		rr := serveAuditLog(service, "/?limit="+strconv.Itoa(limit))

		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.Equal(t, limit, got.Limit)
	}
}

func TestAuditLogAPI_LimitOutOfBoundsIsRejected(t *testing.T) {
	for _, limit := range []string{"0", "201", "-1", "abc", "1.5"} {
		t.Run("limit="+limit, func(t *testing.T) {
			// the service mock has no expectations: it must not be called
			service := NewMockService(t)

			rr := serveAuditLog(service, "/?limit="+url.QueryEscape(limit))

			requireAuditError(t, rr, http.StatusBadRequest, CodeInvalidLimit)
		})
	}
}

func TestAuditLogAPI_ActionFilterAcceptsAListOfKnownActions(t *testing.T) {
	service := NewMockService(t)
	got := expectList(service, emptyPage())

	rr := serveAuditLog(service, "/?action=settings.updated,access.denied")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, []Action{ActionSettingsUpdated, ActionAccessDenied}, got.Filter.Actions)
}

func TestAuditLogAPI_ActorTargetOutcomeAndPeriodFilters(t *testing.T) {
	actor := uuid.New()
	service := NewMockService(t)
	got := expectList(service, emptyPage())
	query := url.Values{
		"actorId":  {actor.String()},
		"targetId": {"google"},
		"outcome":  {"DENIED"},
		"from":     {"2026-12-01T00:00:00Z"},
		"to":       {"2026-12-04T12:00:00+02:00"},
	}

	rr := serveAuditLog(service, "/?"+query.Encode())

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.NotNil(t, got.Filter.ActorID)
	assert.Equal(t, actor, *got.Filter.ActorID)
	assert.Equal(t, new("google"), got.Filter.TargetID, "targets are UUIDs, provider slugs or setting keys")
	require.NotNil(t, got.Filter.Outcome)
	assert.Equal(t, OutcomeDenied, *got.Filter.Outcome)
	require.NotNil(t, got.Filter.From)
	assert.True(t, time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC).Equal(*got.Filter.From))
	require.NotNil(t, got.Filter.To)
	assert.True(t, time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC).Equal(*got.Filter.To), "offsets are converted to the same instant")
}

func TestAuditLogAPI_SuccessOutcomeFilter(t *testing.T) {
	service := NewMockService(t)
	got := expectList(service, emptyPage())

	rr := serveAuditLog(service, "/?outcome=SUCCESS")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.NotNil(t, got.Filter.Outcome)
	assert.Equal(t, OutcomeSuccess, *got.Filter.Outcome)
}

func TestAuditLogAPI_InvalidFiltersAreRejected(t *testing.T) {
	queries := map[string]string{
		"unknown action":          "action=notes.read",
		"reserved action":         "action=user.anonymized",
		"one unknown in the list": "action=settings.updated,notes.read",
		"unknown outcome":         "outcome=FAILED",
		"lower case outcome":      "outcome=denied",
		"from is no RFC 3339":     "from=" + url.QueryEscape("2026-12-01"),
		"to is no date":           "to=yesterday",
		"to before from":          "from=" + url.QueryEscape("2026-12-04T00:00:00Z") + "&to=" + url.QueryEscape("2026-12-03T00:00:00Z"),
	}

	for name, query := range queries {
		t.Run(name, func(t *testing.T) {
			service := NewMockService(t)

			rr := serveAuditLog(service, "/?"+query)

			requireAuditError(t, rr, http.StatusBadRequest, CodeInvalidFilter)
		})
	}
}

func TestAuditLogAPI_InvalidActorIdIsRejected(t *testing.T) {
	service := NewMockService(t)

	rr := serveAuditLog(service, "/?actorId=not-a-uuid")

	requireAuditError(t, rr, http.StatusBadRequest, CodeInvalidID)
}

func TestAuditLogAPI_CursorContinuesAfterItsPosition(t *testing.T) {
	position := Keyset{OccurredAt: time.Date(2026, time.December, 4, 9, 0, 0, 0, time.UTC), ID: uuid.New()}
	cursor := EncodeCursor(position)
	require.NotEmpty(t, cursor)
	service := NewMockService(t)
	got := expectList(service, emptyPage())

	rr := serveAuditLog(service, "/?cursor="+url.QueryEscape(cursor))

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.NotNil(t, got.After)
	assert.Equal(t, position.ID, got.After.ID)
	assert.True(t, position.OccurredAt.Equal(got.After.OccurredAt))
}

func TestAuditLogAPI_InvalidCursorIsRejected(t *testing.T) {
	service := NewMockService(t)

	rr := serveAuditLog(service, "/?cursor=not-a-cursor")

	requireAuditError(t, rr, http.StatusBadRequest, CodeInvalidCursor)
}

func TestAuditLogAPI_ListServiceErrorIsInternalServerError(t *testing.T) {
	service := NewMockService(t)
	service.EXPECT().List(mock.Anything, mock.Anything).Return(Page{}, errors.New("connection lost"))

	rr := serveAuditLog(service, "/")

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

// --- GET /{id} ---

func TestAuditLogAPI_GetReturnsTheEntry(t *testing.T) {
	id := uuid.New()
	actor := uuid.New()
	service := NewMockService(t)
	service.EXPECT().Get(mock.Anything, id).Return(EntryResponse{
		ID:         id,
		OccurredAt: time.Date(2026, time.December, 4, 9, 30, 0, 0, time.UTC),
		Actor:      ActorResponse{Type: ActorTypeAdmin, ID: &actor, Label: new("Ada")},
		Action:     ActionUserDeleted,
		Target:     &TargetResponse{Type: TargetTypeUser, ID: uuid.New().String()},
		Outcome:    OutcomeSuccess,
		ReasonCode: new(ReasonDataSubjectRequest),
		TicketRef:  new("DSR-118"),
		Details:    json.RawMessage(`{}`),
		Receipt:    json.RawMessage(`{"auditId":"` + id.String() + `"}`),
	}, nil)

	rr := serveAuditLog(service, "/"+id.String())

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeObject(t, rr)
	assert.Equal(t, id.String(), body["id"])
	assert.Equal(t, "user.deleted", body["action"])
	assert.Equal(t, "DATA_SUBJECT_REQUEST", body["reasonCode"])
	assert.Equal(t, "DSR-118", body["ticketRef"])
	assert.Equal(t, map[string]any{"auditId": id.String()}, body["receipt"])
}

func TestAuditLogAPI_GetInvalidIdIsRejected(t *testing.T) {
	service := NewMockService(t)

	rr := serveAuditLog(service, "/not-a-uuid")

	requireAuditError(t, rr, http.StatusBadRequest, CodeInvalidID)
}

func TestAuditLogAPI_GetUnknownEntryIsNotFound(t *testing.T) {
	id := uuid.New()
	service := NewMockService(t)
	service.EXPECT().Get(mock.Anything, id).Return(EntryResponse{}, ErrNotFound)

	rr := serveAuditLog(service, "/"+id.String())

	requireAuditError(t, rr, http.StatusNotFound, CodeEntryNotFound)
}

func TestAuditLogAPI_GetServiceErrorIsInternalServerError(t *testing.T) {
	id := uuid.New()
	service := NewMockService(t)
	service.EXPECT().Get(mock.Anything, id).Return(EntryResponse{}, errors.New("connection lost"))

	rr := serveAuditLog(service, "/"+id.String())

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

func TestAuditLogAPI_OffersNoWriteAccess(t *testing.T) {
	service := NewMockService(t)
	router := NewRouter(NewAPI(service))

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, path := range []string{"/", "/" + uuid.New().String()} {
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(method, path, nil))

			assert.Equal(t, http.StatusMethodNotAllowed, rr.Code, "%s %s", method, path)
		}
	}
}
