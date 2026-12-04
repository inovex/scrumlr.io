package revocation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/events"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
)

// the connection managers and the existence cache are the receivers of a revocation
var (
	_ UserConnectionCloser = events.BoardConnectionManager(nil)
	_ UserConnectionCloser = events.SessionRequestConnectionManager(nil)
	_ CacheInvalidator     = (*auth.CachedUserExistenceChecker)(nil)
)

func TestSubject(t *testing.T) {
	userID := uuid.MustParse("6f1b3a52-2d8e-4c3a-9a57-0f6a3c9a1e01")

	assert.Equal(t, "user.6f1b3a52-2d8e-4c3a-9a57-0f6a3c9a1e01.revoked", Subject(userID))
}

func TestPublisher_RevokePublishesTheRevocationOfTheUser(t *testing.T) {
	userID := uuid.New()
	berlin := time.FixedZone("CET", 60*60)
	now := time.Date(2026, 12, 4, 11, 30, 0, 0, berlin)

	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().Now().Return(now)

	var payload any
	client := realtime.NewMockClient(t)
	client.EXPECT().Publish(mock.Anything, fmt.Sprintf("user.%s.revoked", userID), mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, event any) error {
			payload = event
			return nil
		}).Once()

	err := NewPublisher(&realtime.Broker{Con: client}, clock).Revoke(t.Context(), userID)

	require.NoError(t, err)
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	assert.JSONEq(t,
		fmt.Sprintf(`{"userId":%q,"reason":"ACCOUNT_DELETED","at":"2026-12-04T10:30:00Z"}`, userID),
		string(encoded),
		"the payload carries the user, the reason and the time in UTC",
	)
}

func TestPublisher_RevokeReturnsPublishErrors(t *testing.T) {
	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().Now().Return(time.Now()).Maybe()

	publishErr := errors.New("broker unavailable")
	client := realtime.NewMockClient(t)
	client.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything).Return(publishErr)

	err := NewPublisher(&realtime.Broker{Con: client}, clock).Revoke(t.Context(), uuid.New())

	assert.ErrorIs(t, err, publishErr)
}

// revocationFixture is a started subscriber with one cache and two connection managers that record the handled users.
type revocationFixture struct {
	messages chan []byte
	cache    *MockCacheInvalidator
	board    *MockUserConnectionCloser
	requests *MockUserConnectionCloser

	mux     sync.Mutex
	calls   []string
	handled chan uuid.UUID
}

func (f *revocationFixture) record(call string) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.calls = append(f.calls, call)
}

func (f *revocationFixture) recorded() []string {
	f.mux.Lock()
	defer f.mux.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *revocationFixture) expectRevocation(userID uuid.UUID) {
	f.cache.EXPECT().Invalidate(userID).Run(func(uuid.UUID) { f.record("cache") }).Once()
	f.board.EXPECT().CloseUser(mock.Anything, userID).Run(func(context.Context, uuid.UUID) { f.record("board") }).Once()
	f.requests.EXPECT().CloseUser(mock.Anything, userID).Run(func(context.Context, uuid.UUID) {
		f.record("requests")
		f.handled <- userID
	}).Once()
}

func (f *revocationFixture) waitForHandled(t *testing.T) uuid.UUID {
	t.Helper()
	select {
	case userID := <-f.handled:
		return userID
	case <-time.After(time.Second):
		t.Fatal("the revocation was not handled")
		return uuid.Nil()
	}
}

func startSubscriber(t *testing.T) *revocationFixture {
	t.Helper()
	f := &revocationFixture{
		messages: make(chan []byte),
		cache:    NewMockCacheInvalidator(t),
		board:    NewMockUserConnectionCloser(t),
		requests: NewMockUserConnectionCloser(t),
		handled:  make(chan uuid.UUID, 10),
	}

	client := realtime.NewMockClient(t)
	client.EXPECT().SubscribePattern(mock.Anything, "user.*.revoked").Return(f.messages, nil).Once()

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	err := NewSubscriber(&realtime.Broker{Con: client}, f.cache, f.board, f.requests).Start(ctx)
	require.NoError(t, err)
	return f
}

func revocationMessage(userID uuid.UUID) []byte {
	return []byte(fmt.Sprintf(`{"userId":%q,"reason":"ACCOUNT_DELETED","at":"2026-12-04T10:30:00Z"}`, userID))
}

func send(t *testing.T, messages chan []byte, message []byte) {
	t.Helper()
	select {
	case messages <- message:
	case <-time.After(time.Second):
		t.Fatal("the subscriber does not receive revocations")
	}
}

func TestSubscriber_RevocationInvalidatesTheCacheBeforeClosingAllConnectionsOfTheUser(t *testing.T) {
	f := startSubscriber(t)
	userID := uuid.New()
	f.expectRevocation(userID)

	send(t, f.messages, revocationMessage(userID))

	assert.Equal(t, userID, f.waitForHandled(t))
	calls := f.recorded()
	require.Len(t, calls, 3)
	assert.Equal(t, "cache", calls[0], "the user must not pass the existence check again once the sockets are closed")
	assert.ElementsMatch(t, []string{"cache", "board", "requests"}, calls)
}

func TestSubscriber_HandlesEveryRevocation(t *testing.T) {
	f := startSubscriber(t)
	first := uuid.New()
	second := uuid.New()
	f.expectRevocation(first)
	f.expectRevocation(second)

	send(t, f.messages, revocationMessage(first))
	assert.Equal(t, first, f.waitForHandled(t))
	send(t, f.messages, revocationMessage(second))
	assert.Equal(t, second, f.waitForHandled(t))
}

func TestSubscriber_IgnoresInvalidPayloadsAndKeepsListening(t *testing.T) {
	f := startSubscriber(t)
	userID := uuid.New()
	f.expectRevocation(userID) // the mocks fail on any other user

	send(t, f.messages, []byte("not json"))
	send(t, f.messages, []byte(`{"reason":"ACCOUNT_DELETED"}`))
	send(t, f.messages, []byte(`{"userId":"no-uuid","reason":"ACCOUNT_DELETED"}`))
	send(t, f.messages, revocationMessage(userID))

	assert.Equal(t, userID, f.waitForHandled(t))
}

func TestSubscriber_RepeatedRevocationIsHandledAgain(t *testing.T) {
	f := startSubscriber(t)
	userID := uuid.New()
	f.expectRevocation(userID)
	f.expectRevocation(userID)

	send(t, f.messages, revocationMessage(userID))
	f.waitForHandled(t)
	send(t, f.messages, revocationMessage(userID))
	f.waitForHandled(t)
}

func TestSubscriber_StartFailsWhenTheSubscriptionFails(t *testing.T) {
	subscribeErr := errors.New("broker unavailable")
	client := realtime.NewMockClient(t)
	client.EXPECT().SubscribePattern(mock.Anything, "user.*.revoked").Return(nil, subscribeErr)

	err := NewSubscriber(&realtime.Broker{Con: client}, NewMockCacheInvalidator(t)).Start(t.Context())

	assert.ErrorIs(t, err, subscribeErr)
}

func TestSubscriber_StopsWhenTheSubscriptionChannelIsClosed(t *testing.T) {
	f := startSubscriber(t)

	close(f.messages)

	// the mocks fail on any call; give a misbehaving subscriber the chance to handle a zero value
	time.Sleep(50 * time.Millisecond)
	assert.Empty(t, f.recorded())
}
