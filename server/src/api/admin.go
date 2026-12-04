package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/go-chi/render"
	"uuid"

	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/info"
	"scrumlr.io/server/logger"
)

const (
	providerSourceDeployment = "DEPLOYMENT"
	providerStatusOK         = "OK"
)

var unauthorizedError = &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."}

// InstanceAdminContext lets only instance admins pass. Anonymous users and users without the admin role get 403.
func (s *Server) InstanceAdminContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromRequest(r)

		userID, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
		if !ok {
			common.Throw(w, r, unauthorizedError)
			return
		}

		isAdmin, err := s.users.IsInstanceAdmin(r.Context(), userID)
		if errors.Is(err, sql.ErrNoRows) {
			// the signed-in user does not exist (anymore)
			common.Throw(w, r, unauthorizedError)
			return
		}
		if err != nil {
			log.Errorw("unable to check the instance role", "user", userID, "err", err)
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if !isAdmin {
			common.Throw(w, r, common.ForbiddenError(errors.New("only instance admins are allowed to do this")))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// AnonymousHistoryContext rejects anonymous users with 403 ANONYMOUS_HISTORY_DISABLED while the board history is
// disabled for anonymous users.
func (s *Server) AnonymousHistoryContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromRequest(r)

		userID, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
		if !ok {
			log.Errorw("invalid or missing user identifier in context")
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if s.settings.Current(r.Context()).AnonymousHistoryEnabled {
			next.ServeHTTP(w, r)
			return
		}

		user, err := s.users.Get(r.Context(), userID)
		if err != nil {
			log.Errorw("could not fetch user", "user", userID, "err", err)
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if user.AccountType == common.Anonymous {
			common.Throw(w, r, common.ForbiddenErrorWithCode(errors.New("the board history is not available for anonymous users"), codeAnonymousHistoryDisabled))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// AdminProvider is a login provider as shown to instance admins. It never contains secrets.
type AdminProvider struct {
	ID          string             `json:"id"`
	Type        common.AccountType `json:"type"`
	DisplayName *string            `json:"displayName"`
	Source      string             `json:"source"`
	Enabled     bool               `json:"enabled"`
	Status      string             `json:"status"`
	// Current is true if the requesting admin is signed in with this provider.
	Current bool `json:"current"`
}

// AdminProvidersResponse is the body of GET /admin/providers.
type AdminProvidersResponse struct {
	CustomProvidersAvailable bool `json:"customProvidersAvailable"`
	// RedirectURIBase is the start of the callback url of a login provider, followed by "<id>/callback".
	RedirectURIBase string          `json:"redirectUriBase"`
	Providers       []AdminProvider `json:"providers"`
}

// getAdminProviders lists the login providers configured for this deployment (read only).
func (s *Server) getAdminProviders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := logger.FromContext(ctx)

	userID, ok := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)
	if !ok {
		common.Throw(w, r, unauthorizedError)
		return
	}

	user, err := s.users.Get(ctx, userID)
	if err != nil {
		log.Errorw("could not fetch user", "user", userID, "err", err)
		common.Throw(w, r, common.InternalServerError)
		return
	}

	configured := info.ConfiguredProviders(s.auth)
	providers := make([]AdminProvider, 0, len(configured))
	for _, provider := range configured {
		providers = append(providers, AdminProvider{
			ID:      info.ProviderID(provider),
			Type:    provider,
			Source:  providerSourceDeployment,
			Enabled: true,
			Status:  providerStatusOK,
			Current: user.AccountType == provider,
		})
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, AdminProvidersResponse{
		CustomProvidersAvailable: false,
		RedirectURIBase:          s.loginRedirectURIBase,
		Providers:                providers,
	})
}
