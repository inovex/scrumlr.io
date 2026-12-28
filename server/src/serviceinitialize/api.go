package serviceinitialize

import (
	"scrumlr.io/server/auth"
	"scrumlr.io/server/boardtemplates"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/health"
	"scrumlr.io/server/info"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/users"
)

const notImplemented = "Not implemented"

type ApiInitializer struct {
	basePath string
	clock    timeprovider.TimeProvider
}

func NewApiInitializer(basePath string) ApiInitializer {
	initializer := new(ApiInitializer)
	initializer.basePath = basePath
	initializer.clock = timeprovider.NewClock()
	return *initializer
}

func (init *ApiInitializer) InitializeAuthApi(authService auth.AuthService, frontendUrl string, anonymousLoginDisabled bool) auth.AuthApi {
	authApi := auth.NewAuthApi(authService, init.clock, frontendUrl, anonymousLoginDisabled)
	return authApi
}

func (init *ApiInitializer) InitializeBoardApi() {
	// board api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeColumnApi() {
	// column api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeBoardReactionApi() {
	// board reaction api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeBoardTemplateApi(boardTemplateService boardtemplates.BoardTemplateService) boardtemplates.BoardTemplateApi {
	boardTemplateAPI := boardtemplates.NewBoardTemplateApi(boardTemplateService)
	return boardTemplateAPI
}

func (init *ApiInitializer) InitializeColumnTemplateApi(columnTemplateService columntemplates.ColumnTemplateService) columntemplates.ColumnTemplateApi {
	columnTemplateAPI := columntemplates.NewColumnTemplateApi(columnTemplateService)
	return columnTemplateAPI
}

func (init *ApiInitializer) InitializeFeedbackApi(feedbackService feedback.FeedbackService) feedback.FeedbackApi {
	feedbackApi := feedback.NewFeedbackApi(feedbackService)
	return feedbackApi
}

func (init *ApiInitializer) InitializeInfoApi(infoService info.InfoService) info.InfoApi {
	infoApi := info.NewInfoApi(infoService)
	return infoApi
}

func (init *ApiInitializer) InitializeHealthApi(healthService health.HealthService) health.HealthApi {
	healthApi := health.NewHealthApi(healthService)
	return healthApi
}

func (init *ApiInitializer) InitializeReactionApi() {
	// reaction api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeSessionApi(sessionService sessions.SessionService) sessions.SessionApi {
	sessionApi := sessions.NewSessionApi(sessionService)
	return sessionApi
}

func (init *ApiInitializer) InitializeSessionRequestApi() {
	// session request api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeUserApi(userService users.UserService, sessionService sessions.SessionService, allowAnonymousBoardCreation, allowAnonymousCustomTemplates bool) users.UsersApi {
	usersApi := users.NewUserApi(userService, sessionService, allowAnonymousBoardCreation, allowAnonymousCustomTemplates)
	return usersApi
}

func (init *ApiInitializer) InitializeNotesApi() {
	// notes api is currently not initialized through the api initializer
	panic(notImplemented)
}

func (init *ApiInitializer) InitializeVotingApi() {
	// voting api is currently not initialized through the api initializer
	panic(notImplemented)
}
