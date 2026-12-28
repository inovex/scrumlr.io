package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/technical_helper"
)

func TestRegisterRoutes(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)
	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	routes := authRoutes.Routes()
	assert.Len(t, routes, 3)
	assert.Len(t, routes[2].SubRoutes.Routes(), 2)
}

func TestDeleteAuthRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().Logout(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodDelete, "/", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusNoContent, rr.Result().StatusCode)
}

func TestPostLoginAnonymousRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)
	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().LoginAnonymous(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	authRequest := AnonymousSignUpRequest{Name: "Stan"}
	body, err := json.Marshal(authRequest)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/anonymous", bytes.NewReader(body))

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusCreated, rr.Result().StatusCode)
}

func TestPostLoginAnonymousDisabledRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusForbidden)
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().LoginAnonymous(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	authRequest := AnonymousSignUpRequest{Name: "Stan"}
	body, err := json.Marshal(authRequest)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/anonymous", bytes.NewReader(body))

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusForbidden, rr.Result().StatusCode)
}

func TestBeginLoginAppleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/apple", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestBeginLoginAzureRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/azure_ad", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestBeginLoginGithubRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/github", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestBeginLoginGoogleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/google", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestBeginLoginMicrosoftRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/microsoft", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestBeginLoginOidcRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().BeginAuthProviderVerification(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTemporaryRedirect)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/oidc", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)
}

func TestVerifyQueryAppleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/apple/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyQueryAzureRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/azure_ad/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyQueryGithubRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/github/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyQueryGoogleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/google/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyQueryMicrosoftRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/microsoft/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyQueryOidcRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyQueryAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/oidc/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostAppleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/apple/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostAzureRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/azure_ad/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostGithubRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/github/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostGoogleRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/google/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostMicrosoftRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/microsoft/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}

func TestVerifyPostOidcRegistered(t *testing.T) {
	mockAuthApi := NewMockAuthApi(t)

	mockAuthApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		RunAndReturn(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		})

	mockAuthApi.EXPECT().VerifyPostAuthProviderCallback(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusSeeOther)
		})

	router := NewAuthRouter(mockAuthApi)
	authRoutes := router.RegisterRoutes()

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/oidc/callback", nil)

	authRoutes.ServeHTTP(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
}
