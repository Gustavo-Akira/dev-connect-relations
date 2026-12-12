package profile_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	profileRepo "devconnectrelations/internal/adapters/outbound/repository/profile"
	"devconnectrelations/internal/domain/profile"
	"devconnectrelations/internal/tests"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
)

var (
	driver neo4j.DriverWithContext
)

func TestMain(m *testing.M) {
	d, cleanup := tests.SetupNeo4j(&testing.T{})
	driver = d
	if err := profileRepo.EnsureProfileIDConstraint(context.Background(), driver); err != nil {
		cleanup()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func TestCreateAndGetProfile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	repo := profileRepo.NewNeo4jProfileRepository(driver)

	entity := &profile.Profile{
		ConnectId: 123,
		Name:      "Gustavo",
	}

	created, err := repo.CreateProfile(ctx, entity)
	require.NoError(t, err)
	require.Equal(t, entity.Name, created.Name)

	fetched, err := repo.GetProfileByID(ctx, entity.ConnectId)
	require.NoError(t, err)
	require.NotNil(t, fetched)

	require.Equal(t, entity.ConnectId, fetched.ConnectId)
	require.Equal(t, entity.Name, fetched.Name)
}

func TestDeleteProfile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	repo := profileRepo.NewNeo4jProfileRepository(driver)

	entity := &profile.Profile{
		ConnectId: 999,
		Name:      "ToDelete",
	}

	_, err := repo.CreateProfile(ctx, entity)
	require.NoError(t, err)

	err = repo.DeleteProfile(ctx, entity.ConnectId)
	require.NoError(t, err)

	result, err := repo.GetProfileByID(ctx, entity.ConnectId)
	require.NoError(t, err)
	require.Nil(t, result)
}

func TestCreateProfileReplayKeepsStoredName(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	repo := profileRepo.NewNeo4jProfileRepository(driver)
	entity := &profile.Profile{ConnectId: 124, Name: "Original"}

	created, err := repo.CreateProfile(ctx, entity)
	require.NoError(t, err)
	replayed, err := repo.CreateProfile(ctx, &profile.Profile{ConnectId: entity.ConnectId, Name: "Replay"})
	require.NoError(t, err)
	require.Equal(t, created, replayed)
	require.Equal(t, *entity, replayed)
	requireProfileCount(t, ctx, entity.ConnectId, 1)
}

func TestCreateProfileConcurrentlyUsesOneNode(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	repo := profileRepo.NewNeo4jProfileRepository(driver)
	entity := profile.Profile{ConnectId: 125, Name: "Concurrent"}
	const attempts = 8
	start := make(chan struct{})
	results := make(chan error, attempts)
	for range attempts {
		go func() {
			<-start
			input := entity
			_, err := repo.CreateProfile(ctx, &input)
			results <- err
		}()
	}
	close(start)
	for range attempts {
		select {
		case err := <-results:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	requireProfileCount(t, ctx, entity.ConnectId, 1)
}

func requireProfileCount(t *testing.T, ctx context.Context, id, want int64) {
	t.Helper()
	result, err := neo4j.ExecuteQuery(ctx, driver,
		"MATCH (p:Profile {id: $id}) RETURN count(p) AS total",
		map[string]any{"id": id}, neo4j.EagerResultTransformer)
	require.NoError(t, err)
	require.Len(t, result.Records, 1)
	total, ok := result.Records[0].Get("total")
	require.True(t, ok)
	require.Equal(t, want, total)
}
