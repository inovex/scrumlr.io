// Package revocation revokes the sessions of users on all replicas: a revocation is published on the message broker
// and every replica drops the user from its caches and closes the user's websockets.
package revocation

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"uuid"

	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
)

// Reason tells why the sessions of a user were revoked.
type Reason string

// ReasonAccountDeleted revokes the sessions of a deleted user.
const ReasonAccountDeleted Reason = "ACCOUNT_DELETED"

// SubjectPattern matches the revocation subjects of all users.
const SubjectPattern = "user.*.revoked"

// Subject returns the broker subject of the revocations of the user.
func Subject(userID uuid.UUID) string {
	return fmt.Sprintf("user.%s.revoked", userID)
}

// Event is the payload published on the revocation subject.
type Event struct {
	UserID uuid.UUID `json:"userId"`
	Reason Reason    `json:"reason"`
	At     time.Time `json:"at"`
}

// Publisher revokes the sessions of users on all replicas.
type Publisher interface {
	// Revoke publishes the revocation of all sessions of the deleted user.
	Revoke(ctx context.Context, userID uuid.UUID) error
}

type publisher struct {
	broker *realtime.Broker
	clock  timeprovider.TimeProvider
}

func NewPublisher(broker *realtime.Broker, clock timeprovider.TimeProvider) Publisher {
	return &publisher{broker: broker, clock: clock}
}

func (p *publisher) Revoke(ctx context.Context, userID uuid.UUID) error {
	event := Event{UserID: userID, Reason: ReasonAccountDeleted, At: p.clock.Now().UTC()}
	if err := p.broker.Con.Publish(ctx, Subject(userID), event); err != nil {
		return fmt.Errorf("unable to publish the revocation of user %s: %w", userID, err)
	}
	return nil
}

// CacheInvalidator forgets everything cached about the user, e.g. that the user exists.
type CacheInvalidator interface {
	Invalidate(userID uuid.UUID)
}

// UserConnectionCloser closes all websockets of the user on this replica.
type UserConnectionCloser interface {
	CloseUser(ctx context.Context, userID uuid.UUID)
}

// Subscriber handles the revocations published by any replica.
type Subscriber struct {
	broker  *realtime.Broker
	cache   CacheInvalidator
	closers []UserConnectionCloser
}

func NewSubscriber(broker *realtime.Broker, cache CacheInvalidator, closers ...UserConnectionCloser) *Subscriber {
	return &Subscriber{broker: broker, cache: cache, closers: closers}
}

// Start subscribes to the revocations of all users and handles them in the background until the context is done.
// For every revocation the user is first removed from the cache, then all connections of the user are closed.
func (s *Subscriber) Start(ctx context.Context) error {
	messages, err := s.broker.Con.SubscribePattern(ctx, SubjectPattern)
	if err != nil {
		return fmt.Errorf("unable to subscribe to the revocations: %w", err)
	}

	go s.listen(ctx, messages)
	return nil
}

func (s *Subscriber) listen(ctx context.Context, messages chan []byte) {
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-messages:
			if !ok {
				return
			}
			s.handle(ctx, message)
		}
	}
}

func (s *Subscriber) handle(ctx context.Context, message []byte) {
	log := logger.FromContext(ctx)

	var event Event
	if err := json.Unmarshal(message, &event); err != nil {
		log.Warnw("ignoring invalid revocation", "err", err)
		return
	}
	if event.UserID == uuid.Nil() {
		log.Warnw("ignoring revocation without user")
		return
	}

	log.Infow("revoking the sessions of user", "user", event.UserID, "reason", event.Reason)

	// forget the user first, so a closed client cannot pass the existence check again with a cached result
	s.cache.Invalidate(event.UserID)
	for _, closer := range s.closers {
		closer.CloseUser(ctx, event.UserID)
	}
}
