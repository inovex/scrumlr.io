package info

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/timeprovider"
)

var tracer trace.Tracer = otel.Tracer("scrumlr.io/server/info")

type Service struct {
	clock           timeprovider.TimeProvider
	authService     auth.Auth
	feedbackService feedback.FeedbackService
	settings        instancesettings.Reader
	loginProviders  ProviderLister
}

// ProviderLister lists all login providers with their state. *authproviders.Registry implements it.
type ProviderLister interface {
	List() []authproviders.Provider
}

// Option configures optional parts of the info service.
type Option func(*Service)

// WithLoginProviders makes loginProviders and authProvider follow the enabled state and status of the providers.
// Without it, all providers configured by the deployment are listed.
func WithLoginProviders(lister ProviderLister) Option {
	return func(s *Service) {
		s.loginProviders = lister
	}
}

func NewInfoService(authService auth.Auth, feedbackService feedback.FeedbackService, clock timeprovider.TimeProvider, settings instancesettings.Reader, options ...Option) InfoService {
	service := new(Service)
	service.clock = clock
	service.settings = settings

	service.authService = authService
	service.feedbackService = feedbackService

	for _, option := range options {
		option(service)
	}

	return service
}

func (service *Service) Get(ctx context.Context) *Info {
	_, span := tracer.Start(ctx, "scrumlr.info.service.get")
	defer span.End()

	settings := service.settings.Current(ctx)

	info := new(Info)
	info.AnonymousLoginDisabled = !settings.AnonymousLoginEnabled
	info.AllowAnonymousCustomTemplates = settings.AnonymousCustomTemplatesEnabled
	info.AllowAnonymousBoardCreation = settings.AnonymousBoardCreationEnabled
	info.AllowAnonymousHistory = settings.AnonymousHistoryEnabled
	info.AllowAnonymousJoin = settings.AnonymousJoinEnabled
	info.BoardDefaults = BoardDefaults{
		AccessPolicy:          settings.BoardDefaultAccessPolicy,
		ShowAuthors:           settings.BoardDefaultShowAuthors,
		ShowNotesOfOtherUsers: settings.BoardDefaultShowNotesOfOtherUsers,
		ShowNoteReactions:     settings.BoardDefaultShowNoteReactions,
		AllowStacking:         settings.BoardDefaultAllowStacking,
	}
	info.AllowedAccessPolicies = append(make([]string, 0, len(settings.AllowedAccessPolicies)), settings.AllowedAccessPolicies...)

	info.AuthProvider = ConfiguredProviders(service.authService)
	info.LoginProviders = make([]LoginProvider, 0, len(info.AuthProvider))
	for _, provider := range info.AuthProvider {
		info.LoginProviders = append(info.LoginProviders, LoginProvider{ID: ProviderID(provider), Type: provider})
	}

	info.FeedbackEnabled = service.feedbackService.Enabled()
	info.ServerTime = service.clock.Now()

	return info
}
