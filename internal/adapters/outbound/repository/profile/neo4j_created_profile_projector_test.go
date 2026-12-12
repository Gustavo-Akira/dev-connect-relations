package profile_test

import (
	"context"
	"testing"

	repository "devconnectrelations/internal/adapters/outbound/repository/profile"
	"devconnectrelations/internal/domain/city"
	"devconnectrelations/internal/domain/profile"
	"devconnectrelations/internal/domain/stack"
	"devconnectrelations/internal/tests"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
)

func TestCreatedProfileProjection(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	require.NoError(t, repository.EnsureProfileIDConstraint(ctx, driver))
	projector := repository.NewNeo4jCreatedProfileProjector(driver)

	query := func(t *testing.T, cypher string, params map[string]any) []*neo4j.Record {
		t.Helper()
		result, err := neo4j.ExecuteQuery(ctx, driver, cypher, params, neo4j.EagerResultTransformer)
		require.NoError(t, err)
		return result.Records
	}

	t.Run("writes the complete graph and replays without adding links", func(t *testing.T) {
		p := profile.Profile{ConnectId: 101, Name: "Original"}
		c := city.NewCity("São Paulo", "BR", "SP")
		stacks := []stack.Stack{{Name: "go"}, {Name: "java"}, {Name: "go"}}
		require.NoError(t, projector.Project(ctx, p, *c, stacks))
		p.Name = "Replay must not overwrite"
		require.NoError(t, projector.Project(ctx, p, *c, stacks))

		records := query(t, `
MATCH (p:Profile {id: $id})
OPTIONAL MATCH (p)-[l:LIVES_IN]->(c:City)
WITH p, collect(c.full_name) AS cities, count(l) AS cityLinks
OPTIONAL MATCH (p)-[u:USES]->(s:Stack)
RETURN p.name, cities, cityLinks, collect(s.name), count(u)
`, map[string]any{"id": p.ConnectId})
		require.Len(t, records, 1)
		values := records[0].Values
		require.Equal(t, "Original", values[0])
		require.Equal(t, []any{c.GetFullName()}, values[1])
		require.Equal(t, int64(1), values[2])
		require.ElementsMatch(t, []any{"go", "java"}, values[3])
		require.Equal(t, int64(2), values[4])
	})

	t.Run("keeps the city link when the stack list is empty", func(t *testing.T) {
		p := profile.Profile{ConnectId: 102, Name: "No stacks"}
		c := city.NewCity("Recife", "BR", "PE")
		require.NoError(t, projector.Project(ctx, p, *c, nil))

		records := query(t, `
MATCH (p:Profile {id: $id})-[:LIVES_IN]->(c:City)
OPTIONAL MATCH (p)-[u:USES]->(:Stack)
RETURN c.full_name, count(u)
`, map[string]any{"id": p.ConnectId})
		require.Len(t, records, 1)
		require.Equal(t, []any{c.GetFullName(), int64(0)}, records[0].Values)
	})

	t.Run("rolls back profile on city write failure and allows a retry", func(t *testing.T) {
		query(t, "CREATE CONSTRAINT test_city_name_unique FOR (c:City) REQUIRE c.name IS UNIQUE", nil)

		p := profile.Profile{ConnectId: 103, Name: "Retry"}
		c := city.NewCity("Springfield", "US", "IL")
		// Use the normalized name to force a constraint failure at city creation.
		query(t, "CREATE (:City {name: $name, full_name: 'Existing identity'})", map[string]any{"name": c.Name})
		stacks := []stack.Stack{{Name: "retry-stack"}}
		err := projector.Project(ctx, p, *c, stacks)
		var neoErr *neo4j.Neo4jError
		require.ErrorAs(t, err, &neoErr)
		require.Equal(t, "Neo.ClientError.Schema.ConstraintValidationFailed", neoErr.Code)

		records := query(t, "MATCH (p:Profile {id: $id}) RETURN count(p)", map[string]any{"id": p.ConnectId})
		require.Equal(t, int64(0), records[0].Values[0])
		records = query(t, "MATCH (s:Stack {name: 'retry-stack'}) RETURN count(s)", nil)
		require.Equal(t, int64(0), records[0].Values[0])

		query(t, "DROP CONSTRAINT test_city_name_unique", nil)
		require.NoError(t, projector.Project(ctx, p, *c, stacks))
		records = query(t, `
MATCH (c:City {full_name: $city})<-[:LIVES_IN]-(p:Profile {id: $id})-[:USES]->(:Stack {name: 'retry-stack'})
RETURN count(p)
`, map[string]any{"id": p.ConnectId, "city": c.GetFullName()})
		require.Equal(t, int64(1), records[0].Values[0])
	})
}
