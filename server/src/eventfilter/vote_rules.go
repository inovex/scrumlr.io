package eventfilter

import (
	"context"
	"errors"
	"sync"

	"uuid"

	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/votings"
)

type voteEventRules struct {
}

func NewVoteRuleFilter() FilterRule {
	filterRule := new(voteEventRules)

	return filterRule
}

func (voteRules *voteEventRules) Supports(ctx context.Context, eventType realtime.BoardEventType) bool {
	switch eventType {
	case realtime.BoardEventVotesDeleted:
		return true
	default:
		return false
	}
}

func (voteRules *voteEventRules) Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) UserFilter {
	log := logger.FromContext(ctx)

	if event.Type != realtime.BoardEventVotesDeleted {
		return func(uuid.UUID) (*realtime.BoardEvent, error) {
			return nil, errors.New("event not supported")
		}
	}

	votes := sync.OnceValues(func() ([]*votings.Vote, error) {
		return technical_helper.UnmarshalSlice[votings.Vote](event.Data)
	})

	return func(userId uuid.UUID) (*realtime.BoardEvent, error) {
		votes, err := votes()
		if err != nil {
			log.Errorw("unable to parse deleteVotes in event filter", "err", err)
			return nil, err
		}

		return &realtime.BoardEvent{
			Type: event.Type,
			Data: technical_helper.Filter(votes, func(vote *votings.Vote) bool {
				return vote.User == userId
			}),
		}, nil
	}
}
