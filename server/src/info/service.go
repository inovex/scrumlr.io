package info

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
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
}

func NewInfoService(authService auth.Auth, feedbackService feedback.FeedbackService, clock timeprovider.TimeProvider, settings instancesettings.Reader) InfoService {
	service := new(Service)
	service.clock = clock
	service.settings = settings

	service.authService = authService
	service.feedbackService = feedbackService

	return service
}

func (service *Service) Get(ctx context.Context) *Info {
	_, span := tracer.Start(ctx, "scrumlr.info.service.get")
	defer span.End()

	// not implemented yet: values of the instance settings and the login providers
	info := new(Info)

	info.AuthProvider = make([]common.AccountType, 0, 6)
	for _, provider := range []common.AccountType{common.Google, common.GitHub, common.Microsoft, common.AzureAd, common.Apple, common.TypeOIDC} {
		if service.authService.Exists(provider) {
			info.AuthProvider = append(info.AuthProvider, provider)
		}
	}

	info.FeedbackEnabled = service.feedbackService.Enabled()
	info.ServerTime = service.clock.Now()

	return info
}
