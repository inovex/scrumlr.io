package eventfilter

import (
	"context"
	"errors"
	"sync"

	"uuid"

	"scrumlr.io/server/columns"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
)

type columnEventRules struct {
	sessionService sessions.SessionService
}

func NewColumnRuleFilter(sessionService sessions.SessionService) FilterRule {
	filterRule := new(columnEventRules)
	filterRule.sessionService = sessionService

	return filterRule
}

func (columnRules *columnEventRules) Supports(ctx context.Context, eventType realtime.BoardEventType) bool {
	switch eventType {
	case realtime.BoardEventColumnsUpdated:
		return true
	default:
		return false
	}
}

func (columnRules *columnEventRules) Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) UserFilter {
	log := logger.FromContext(ctx)

	if event.Type != realtime.BoardEventColumnsUpdated {
		return func(uuid.UUID) (*realtime.BoardEvent, error) {
			return nil, errors.New("event not supported")
		}
	}

	session := boardSessions(ctx, columnRules.sessionService, boardId)

	visibleColumnsEvent := sync.OnceValues(func() (*realtime.BoardEvent, error) {
		eventColumns, err := columns.UnmarshallColumnData(event.Data)
		if err != nil {
			log.Errorw("unable to parse columnUpdated in event filter", "err", err)
			return nil, err
		}

		return &realtime.BoardEvent{
			Type: event.Type,
			Data: eventColumns.FilterVisibleColumns(),
		}, nil
	})

	return func(userId uuid.UUID) (*realtime.BoardEvent, error) {
		session, err := session(userId)
		if err != nil {
			return nil, err
		}

		if session.Role.CanSeeHiddenColumns() {
			return event, nil
		}

		// the filtered event does not depend on the user, so it is shared
		return visibleColumnsEvent()
	}
}
