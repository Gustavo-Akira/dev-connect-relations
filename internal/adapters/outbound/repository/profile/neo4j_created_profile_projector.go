package profile

import (
	"context"
	"fmt"

	"devconnectrelations/internal/domain/city"
	"devconnectrelations/internal/domain/profile"
	"devconnectrelations/internal/domain/stack"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

type Neo4jCreatedProfileProjector struct {
	driver neo4j.DriverWithContext
}

func NewNeo4jCreatedProfileProjector(driver neo4j.DriverWithContext) *Neo4jCreatedProfileProjector {
	return &Neo4jCreatedProfileProjector{driver: driver}
}

// Project writes the entire graph projection in one Neo4j transaction.
// MERGE lets a replay fill missing links without overwriting the original name.
func (r *Neo4jCreatedProfileProjector) Project(ctx context.Context, p profile.Profile, c city.City, stacks []stack.Stack) error {
	names := make([]string, 0, len(stacks))
	for _, s := range stacks {
		names = append(names, s.Name)
	}

	const query = `
MERGE (p:Profile {id: $id})
ON CREATE SET p.name = $name
MERGE (c:City {full_name: $cityKey})
ON CREATE SET c.name = $cityName, c.state = $cityState, c.country = $cityCountry
MERGE (p)-[:LIVES_IN]->(c)
FOREACH (stackName IN $stacks |
    MERGE (s:Stack {name: stackName})
    MERGE (p)-[:USES]->(s)
)`

	_, err := neo4j.ExecuteQuery(ctx, r.driver, query, map[string]any{
		"id":          p.ConnectId,
		"name":        p.Name,
		"cityKey":     c.GetFullName(),
		"cityName":    c.Name,
		"cityState":   c.State,
		"cityCountry": c.Country,
		"stacks":      names,
	}, neo4j.EagerResultTransformer)
	if err != nil {
		return fmt.Errorf("project created profile %d: %w", p.ConnectId, err)
	}
	return nil
}
