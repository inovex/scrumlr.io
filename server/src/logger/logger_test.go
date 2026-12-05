package logger

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// serveLogged serves target through ChiZapLogger and returns the logged address.
func serveLogged(t *testing.T, target string) string {
	t.Helper()
	core, logs := observer.New(zap.InfoLevel)
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request = request.WithContext(AddLoggerToContext(request.Context(), zap.New(core).Sugar()))
	handler := ChiZapLogger()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	handler.ServeHTTP(httptest.NewRecorder(), request)

	require.Equal(t, 1, logs.Len())
	address, ok := logs.All()[0].ContextMap()["address"].(string)
	require.True(t, ok)
	return address
}

func TestChiZapLogger_LogsTheQueryOfOrdinaryRequests(t *testing.T) {
	address := serveLogged(t, "/api/boards?limit=5")

	assert.Contains(t, address, "/api/boards?limit=5")
}

func TestChiZapLogger_NeverLogsTheQueryOfAdminUserRequests(t *testing.T) {
	for _, target := range []string{
		"/admin/users?query=Ada+Lovelace",
		"/api/admin/users?query=sub%3A108234567890123456789&accountType=GOOGLE",
		"/api/admin/users/9f1c5e2a-0000-4000-8000-000000000001/boards?cursor=abc&limit=10",
	} {
		t.Run(target, func(t *testing.T) {
			address := serveLogged(t, target)

			assert.Contains(t, address, "/admin/users")
			assert.NotContains(t, address, "?")
			assert.NotContains(t, address, "Ada")
			assert.NotContains(t, address, "108234567890123456789")
		})
	}
}

func TestChiZapLogger_KeepsTheQueryOfPathsThatOnlyStartLikeAdminUsers(t *testing.T) {
	address := serveLogged(t, "/admin/usersettings?x=1")

	assert.Contains(t, address, "?x=1")
}
