package relation

import (
	"context"
	"devconnectrelations/internal/application/relations"
	domain "devconnectrelations/internal/domain/profile_relation/relation"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

// The same predicate is applied to the page and its count. Incoming blocks
// are deliberately excluded: the blocked person does not own that block.
const categoryMatch = `
	MATCH (owner:Profile {id:$ownerId})-[r:Relation]-(other:Profile)
	WHERE owner <> other AND (
		($category = 'incoming' AND r.type = 'FRIEND' AND r.status = 'PENDING' AND endNode(r) = owner)
		OR ($category = 'outgoing' AND r.type = 'FRIEND' AND r.status = 'PENDING' AND startNode(r) = owner)
		OR ($category = 'friends' AND r.type = 'FRIEND' AND r.status = 'ACCEPTED')
		OR ($category = 'blocks' AND r.type = 'BLOCK' AND startNode(r) = owner)
	)
`

func (r *Neo4jRelationRepository) ReadCategory(ctx context.Context, ownerID int64, category relations.Category, offset, limit int64) ([]domain.Relation, int64, error) {
	params := map[string]any{"ownerId": ownerID, "category": string(category), "offset": offset, "limit": limit}
	count, err := neo4j.ExecuteQuery(ctx, r.driver, categoryMatch+"RETURN count(r) AS total", params, neo4j.EagerResultTransformer, neo4j.ExecuteQueryWithReadersRouting())
	if err != nil {
		return nil, 0, err
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, categoryMatch+`
		RETURN startNode(r).id AS fromId, startNode(r).name AS fromName,
		       endNode(r).id AS toId, endNode(r).name AS toName,
		       r.type AS type, r.status AS status
		ORDER BY other.id, elementId(r)
		SKIP $offset LIMIT $limit`, params, neo4j.EagerResultTransformer, neo4j.ExecuteQueryWithReadersRouting())
	if err != nil {
		return nil, 0, err
	}
	items := make([]domain.Relation, 0, len(result.Records))
	for _, record := range result.Records {
		items = append(items, domain.Relation{
			FromID: record.Values[0].(int64), FromProfileName: record.Values[1].(string),
			ToID: record.Values[2].(int64), ToProfileName: record.Values[3].(string),
			Type: domain.RelationType(record.Values[4].(string)), Status: domain.RelationStatus(record.Values[5].(string)),
		})
	}
	return items, count.Records[0].Values[0].(int64), nil
}
