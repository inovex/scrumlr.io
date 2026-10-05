package auth

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"uuid"

	"github.com/go-chi/jwtauth/v5"
	"github.com/lestrrat-go/jwx/v3/jwt"
	"golang.org/x/crypto/ssh"
	"scrumlr.io/server/account"
	"scrumlr.io/server/auth/devkeys"
	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/users"
)

type UserInformation struct {
	Provider  account.Type
	Ident     string
	Name      string
	AvatarURL string
}

type AuthProvider interface {
	AuthUrl(state string) string
	Authenticate(ctx context.Context, code string) (*UserInformation, error)
}

type Service struct {
	userService users.UserService
	providers   map[account.Type]AuthProvider

	unsafeAuth *jwtauth.JWTAuth
	auth       *jwtauth.JWTAuth
}

func NewAuthService(ctx context.Context, userService users.UserService, privateKey string, unsafePrivateKey string, opts ...AuthOptions) (AuthService, error) {
	var options options
	for _, opt := range opts {
		err := opt(&options)
		if err != nil {
			return nil, err
		}
	}

	service := new(Service)
	service.providers = options.provider
	service.userService = userService

	err := service.initializeJWTAuth(ctx, privateKey, unsafePrivateKey)
	if err != nil {
		return nil, err
	}

	logger.FromContext(ctx).Infof("Configured auth providers: %v", service.ConfiguredProvider())

	return service, nil
}

func (service *Service) LoginAnonymous(ctx context.Context, userName string) (*users.User, string, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.auth.service.login_anonymous")
	defer span.End()
	log := logger.FromContext(ctx)

	user, err := service.userService.Create(ctx, "", userName, "", account.Anonymous)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create anonyoums user"))
		return nil, "", err
	}

	token, err := service.signTokenClaims(map[string]any{"id": user.ID})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to generate token string"))
		log.Errorw("unable to generate token string", "err", err)
		return nil, "", common.InternalServerError
	}

	return user, token, err
}

func (service *Service) Login(ctx context.Context, code string, accountType account.Type, postUserInfo string) (string, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.auth.service.login")
	defer span.End()
	log := logger.FromContext(ctx)

	provider, err := service.GetProvider(accountType)
	if err != nil {
		log.Infow("auth provider not configured", "type", accountType)
		return "", err
	}

	userInfo, err := provider.Authenticate(ctx, code)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to complete user auth"))
		return "", err
	}

	var user *users.User
	if postUserInfo != "" && accountType == account.Apple {
		appleUser, err := extractAppleUser(postUserInfo)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to extract user data"))
			log.Debugw("failed to extract user data", "err", err)
			return "", err
		}

		if appleUser != nil {
			userInfo.Name = strings.TrimSpace(fmt.Sprintf("%s %s", appleUser.Name.FirstName, appleUser.Name.LastName))
		}

		// apple omits the user name on the second login or if the user decides to not share their name
		// check if the user already exist
		if userInfo.Name == "" {
			var exists bool
			user, exists, err = service.userService.ExternalUserExists(ctx, userInfo.Ident, accountType)
			if err != nil {
				otel.RecordErrorSpan(span, err, new("failed check if user exists"))
				return "", err
			}

			if !exists {
				// if the user does not exists and the user didn't send a user name set a user name
				userInfo.Name = "Anonymous Apple User"
			}
		}
	}

	if user == nil {
		user, err = service.userService.Create(ctx, userInfo.Ident, userInfo.Name, userInfo.AvatarURL, userInfo.Provider)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to create user"))
			return "", err
		}
	}

	token, err := service.signTokenClaims(map[string]any{"id": user.ID})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to generate token string"))
		log.Errorw("unable to generate token string", "err", err)
		return "", err
	}

	return token, nil
}

func (service *Service) HasUnsafeKey() bool {
	return service.unsafeAuth != nil
}

func (service *Service) VerifyToken(ctx context.Context, token string) (jwt.Token, error) {
	return jwtauth.VerifyToken(service.auth, token)
}

func (service *Service) Authenticator() func(http.Handler) http.Handler {
	return jwtauth.Authenticator(service.auth)
}

func (service *Service) MigrateUnsafeKey(ctx context.Context, tokenString string) (jwt.Token, string, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.auth.service.migrate_unsafe_key")
	defer span.End()
	log := logger.FromContext(ctx)

	if service.unsafeAuth == nil {
		return nil, "", errors.New("unsafe key not configured")
	}

	token, err := jwtauth.VerifyToken(service.unsafeAuth, tokenString)
	if err != nil {
		return nil, "", err
	}

	var id string
	err = token.Get("id", &id)
	if err != nil {
		return nil, "", err
	}

	userId, err := uuid.Parse(id)
	if err != nil {
		return nil, "", err
	}

	canMigrate, err := service.userService.IsUserAvailableForKeyMigration(ctx, userId)
	if err != nil {
		log.Errorw("failed to check for key migration", "err", err)
		return nil, "", err
	}

	if !canMigrate {
		err := errors.New("not permitted to access key rotation")
		log.Errorw("not permitted to access key rotation", "err", err)
		return nil, "", err
	}

	newToken, err := service.signTokenClaims(map[string]any{"id": userId})
	if err != nil {
		log.Errorw("failed to sign claims", "err", err)
		return nil, "", err
	}

	_, err = service.userService.SetKeyMigration(ctx, userId)
	if err != nil {
		log.Errorw("failed to set key migration", "err", err)
	}

	return token, newToken, nil
}

func (service *Service) ConfiguredProvider() []account.Type {
	configured := make([]account.Type, 0, len(service.providers))

	for key := range service.providers {
		configured = append(configured, key)
	}

	slices.Sort(configured)

	return configured
}

func (service *Service) GetProvider(accountType account.Type) (AuthProvider, error) {
	provider, ok := service.providers[accountType]
	if !ok {
		return nil, fmt.Errorf("provider for %s not configured", strings.ToLower(string(accountType)))
	}

	return provider, nil
}

func (service *Service) signTokenClaims(claims map[string]any) (string, error) {
	_, token, err := service.auth.Encode(claims)
	return token, err
}

func (service *Service) initializeJWTAuth(ctx context.Context, privateKeyString string, unsafePrivateKeyString string) error {
	log := logger.FromContext(ctx)

	if privateKeyString == "" {
		log.Warnw("invalid keypair config, falling back to dev keys!")
		privateKeyString = devkeys.PrivateKey
	}

	if unsafePrivateKeyString != "" {
		unsafeKey, err := ssh.ParseRawPrivateKey([]byte(unsafePrivateKeyString))
		if err != nil {
			return fmt.Errorf("unable to parse unsafe auth keys: %w", err)
		}

		unsafePrivateKey, ok := unsafeKey.(*ecdsa.PrivateKey)
		if !ok {
			return errors.New("the provided unsafe keys are no ecdsa keys")
		}

		service.unsafeAuth = jwtauth.New("ES512", unsafePrivateKey, unsafePrivateKey.PublicKey)
	}

	key, err := ssh.ParseRawPrivateKey([]byte(privateKeyString))
	if err != nil {
		return fmt.Errorf("unable to parse auth keys: %w", err)
	}

	privateKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return errors.New("the provided keys are no ecdsa keys")
	}

	service.auth = jwtauth.New("ES512", privateKey, privateKey.PublicKey)

	return nil
}

func extractAppleUser(userInfo string) (*appleUserInfo, error) {
	if userInfo == "" {
		return nil, nil
	}

	var user appleUserInfo
	err := json.Unmarshal([]byte(userInfo), &user)
	if err != nil {
		return nil, fmt.Errorf("failed to extract user: %v", err)
	}

	return &user, nil
}
