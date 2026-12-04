package users

import (
	"errors"
	"net/http"

	"uuid"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
)

func (api *API) IsAccountOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, span := tracer.Start(r.Context(), "scrumlr.user.api.context.is_account_owner")
		defer span.End()
		log := logger.FromContext(ctx)

		userId, ok := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)
		if !ok {
			err := errors.New(improperUserIDMessage)
			otel.RecordErrorSpan(span, err, nil)
			log.Errorw(improperUserIDMessage)
			common.Throw(w, r, common.BadRequestError(err))
			return
		}

		requestID := chi.URLParam(r, "user")
		requestedUserID, err := uuid.Parse(requestID)
		if err != nil {
			otel.RecordErrorSpan(span, err, new(parseUUIDFailureMessage))
			log.Errorw(parseUUIDFailureMessage, "err", err)
			common.Throw(w, r, common.BadRequestError(err))
			return
		}

		span.SetAttributes(
			attribute.String("scrumlr.user.api.context.is_account_owner.userId", userId.String()),
			attribute.String("scrumlr.user.api.context.is_account_owner.requestedUserId", requestedUserID.String()),
		)

		if userId != requestedUserID {
			err := errors.New("requested user does not match authenticated user")
			otel.RecordErrorSpan(span, err, new("requested user does not match authenticated user"))
			log.Errorw("requested user does not match authenticated user", "requestedUserId", requestedUserID.String(), "userId", userId.String())
			common.Throw(w, r, common.BadRequestError(err))
			return
		}

		next.ServeHTTP(w, r)
	})
}
