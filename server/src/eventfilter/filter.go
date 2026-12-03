package eventfilter

import (
	"context"

	"uuid"

	"scrumlr.io/server/realtime"
)

// UserFilter returns the event as it should be seen by the given user.
type UserFilter func(userId uuid.UUID) (*realtime.BoardEvent, error)

type FilterRule interface {
	Supports(ctx context.Context, eventType realtime.BoardEventType) bool
	// Prepare returns the filter for a single event. Data that is required to filter the
	// event is loaded at most once and shared by all users the filter is applied for.
	Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) UserFilter
}

type EventFilter interface {
	// Prepare returns a function that filters the event for a user of the board.
	// The function returns nil if the event could not be filtered for the user.
	Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) func(userId uuid.UUID) *realtime.BoardEvent
}

type eventFilter struct {
	filterRules []FilterRule
}

func NewEventFilter(filterRules ...FilterRule) EventFilter {
	filter := new(eventFilter)
	filter.filterRules = filterRules

	return filter
}

func (filter *eventFilter) Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) func(userId uuid.UUID) *realtime.BoardEvent {
	for _, filter := range filter.filterRules {
		if filter.Supports(ctx, event.Type) {
			userFilter := filter.Prepare(ctx, event, boardId)

			return func(userId uuid.UUID) *realtime.BoardEvent {
				filteredEvent, err := userFilter(userId)
				if err != nil {
					return nil
				}

				return filteredEvent
			}
		}
	}

	return func(uuid.UUID) *realtime.BoardEvent {
		return event
	}
}
