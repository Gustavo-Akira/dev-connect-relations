package profile_created

import (
	"context"
	"errors"
	"testing"

	"devconnectrelations/internal/domain/city"
	"devconnectrelations/internal/domain/profile"
	"devconnectrelations/internal/domain/stack"

	"github.com/stretchr/testify/require"
)

type projectorFunc func(context.Context, profile.Profile, city.City, []stack.Stack) error

func (f projectorFunc) Project(ctx context.Context, p profile.Profile, c city.City, stacks []stack.Stack) error {
	return f(ctx, p, c, stacks)
}

func TestProjectMessageUsesDomainKeysAndReturnsProjectionError(t *testing.T) {
	failure := errors.New("graph unavailable")
	calls := 0
	consumer := KafkaProfileCreatedConsumer{projector: projectorFunc(func(_ context.Context, p profile.Profile, c city.City, stacks []stack.Stack) error {
		calls++
		require.Equal(t, profile.Profile{ConnectId: 42, Name: "Ana"}, p)
		require.Equal(t, *city.NewCity("São Paulo", "BR", "SP"), c)
		require.Equal(t, []stack.Stack{{Name: "go"}, {Name: "java"}}, stacks)
		return failure
	})}

	err := consumer.projectMessage(context.Background(), []byte(`{"id":42,"name":"Ana","city":"São Paulo","country":"BR","state":"SP","stack":["Go","Java"]}`))
	require.ErrorIs(t, err, failure)
	require.Equal(t, 1, calls)
}

func TestProjectMessageRejectsInvalidEventsBeforeWriting(t *testing.T) {
	consumer := KafkaProfileCreatedConsumer{projector: projectorFunc(func(context.Context, profile.Profile, city.City, []stack.Stack) error {
		t.Fatal("invalid event reached projector")
		return nil
	})}
	for _, payload := range []string{`{`, `{"name":"Ana"}`, `{"id":42,"name":"Ana","stack":["Go",""]}`} {
		require.Error(t, consumer.projectMessage(context.Background(), []byte(payload)))
	}
}
