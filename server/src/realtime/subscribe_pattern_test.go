package realtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/testcontainers/testcontainers-go/modules/nats"
	"github.com/testcontainers/testcontainers-go/modules/redis"

	"scrumlr.io/server/initialize"
)

// Starts NATS and Redis containers; not part of the unit test run.
type SubscribePatternIntegrationTestSuite struct {
	suite.Suite
	natsContainer         *nats.NATSContainer
	redisContainer        *redis.RedisContainer
	natsConnectionString  string
	redisConnectionString string
}

func TestSubscribePatternIntegrationTestSuite(t *testing.T) {
	suite.Run(t, new(SubscribePatternIntegrationTestSuite))
}

func (suite *SubscribePatternIntegrationTestSuite) SetupSuite() {
	suite.natsContainer, suite.natsConnectionString = initialize.StartTestNats()
	suite.redisContainer, suite.redisConnectionString = initialize.StartTestRedis()
}

func (suite *SubscribePatternIntegrationTestSuite) TearDownSuite() {
	initialize.StopTestNats(suite.natsContainer)
	initialize.StopTestRedis(suite.redisContainer)
}

func (suite *SubscribePatternIntegrationTestSuite) brokers() map[string]*Broker {
	t := suite.T()
	natsBroker, err := NewNats(suite.natsConnectionString)
	require.NoError(t, err)
	redisBroker, err := NewRedis(RedisServer{Addr: suite.redisConnectionString})
	require.NoError(t, err)
	return map[string]*Broker{"nats": natsBroker, "redis": redisBroker}
}

func receive(t *testing.T, messages chan []byte) []byte {
	t.Helper()
	select {
	case message := <-messages:
		return message
	case <-time.After(5 * time.Second):
		t.Fatal("no message received")
		return nil
	}
}

func (suite *SubscribePatternIntegrationTestSuite) Test_SubscribePattern_ReceivesMessagesOfAllMatchingSubjects() {
	for name, broker := range suite.brokers() {
		suite.Run(name, func() {
			t := suite.T()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			messages, err := broker.Con.SubscribePattern(ctx, "user.*.revoked")
			require.NoError(t, err)

			first := uuid.New()
			second := uuid.New()
			require.NoError(t, broker.Con.Publish(ctx, fmt.Sprintf("user.%s.revoked", first), map[string]string{"userId": first.String()}))
			require.NoError(t, broker.Con.Publish(ctx, fmt.Sprintf("user.%s.revoked", second), map[string]string{"userId": second.String()}))

			assert.JSONEq(t, fmt.Sprintf(`{"userId":%q}`, first), string(receive(t, messages)))
			assert.JSONEq(t, fmt.Sprintf(`{"userId":%q}`, second), string(receive(t, messages)))
		})
	}
}

func (suite *SubscribePatternIntegrationTestSuite) Test_SubscribePattern_IgnoresOtherSubjects() {
	for name, broker := range suite.brokers() {
		suite.Run(name, func() {
			t := suite.T()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			messages, err := broker.Con.SubscribePattern(ctx, "user.*.revoked")
			require.NoError(t, err)

			require.NoError(t, broker.Con.Publish(ctx, fmt.Sprintf("board.%s", uuid.New()), map[string]string{"type": "BOARD_UPDATED"}))
			require.NoError(t, broker.Con.Publish(ctx, fmt.Sprintf("user.%s.revoked", uuid.New()), map[string]string{"marker": "revoked"}))

			assert.JSONEq(t, `{"marker":"revoked"}`, string(receive(t, messages)))
		})
	}
}

func (suite *SubscribePatternIntegrationTestSuite) Test_SubscribePattern_ClosesTheChannelWhenTheContextIsDone() {
	for name, broker := range suite.brokers() {
		suite.Run(name, func() {
			t := suite.T()
			ctx, cancel := context.WithCancel(context.Background())

			messages, err := broker.Con.SubscribePattern(ctx, "user.*.revoked")
			require.NoError(t, err)

			cancel()

			select {
			case _, open := <-messages:
				assert.False(t, open)
			case <-time.After(5 * time.Second):
				t.Fatal("the channel must be closed when the context is done")
			}
		})
	}
}
