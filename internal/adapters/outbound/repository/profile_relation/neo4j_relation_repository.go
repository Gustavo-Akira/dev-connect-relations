package relation

import (
	"context"
	domain "devconnectrelations/internal/domain/profile_relation/relation"
	"devconnectrelations/internal/domain/recommendation"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
)

type Neo4jRelationRepository struct {
	driver neo4j.DriverWithContext
}

func NewNeo4jRelationRepository(driver neo4j.DriverWithContext) *Neo4jRelationRepository {
	return &Neo4jRelationRepository{driver: driver}
}

func (r *Neo4jRelationRepository) CreateRelation(ctx context.Context, relation domain.Relation) (domain.Relation, error) {
	params := map[string]any{
		"fromId":   relation.FromID,
		"targetId": relation.ToID,
		"type":     relation.Type,
		"status":   relation.Status,
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, "MATCH (fromPerson:Profile {id: $fromId}), (toPerson:Profile {id:$targetId}) OPTIONAL MATCH (fromPerson)-[r:Relation]-(toPerson) DELETE r MERGE (fromPerson)-[newR:Relation{type:$type, status:$status}]->(toPerson) RETURN fromPerson", params, neo4j.EagerResultTransformer)
	if err != nil {
		return domain.Relation{}, err
	}
	println(result.Records)
	return relation, nil
}

func (r *Neo4jRelationRepository) GetRelationByFromIdAndToId(ctx context.Context, fromId int64, toId int64) (*domain.Relation, error) {
	params := map[string]any{
		"fromId": fromId,
		"toId":   toId,
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, "MATCH (a:Profile {id: $fromId})-[r:Relation]-(b:Profile {id: $toId}) RETURN r, a AS a, b AS b, id(startNode(r)) AS startId, id(endNode(r)) AS endId", params, neo4j.EagerResultTransformer)
	if err != nil {
		return nil, err
	}
	if len(result.Records) == 0 {
		return nil, nil
	}
	record := result.Records[0]
	relationNode, _ := record.Get("r")
	aNode, _ := record.Get("a")
	bNode, _ := record.Get("b")
	startIdVal, _ := record.Get("startId")
	relationProps := relationNode.(neo4j.Relationship).Props
	startId := startIdVal.(int64)

	var fromNode neo4j.Node
	var toNode neo4j.Node
	if startId == aNode.(neo4j.Node).Id {
		fromNode = aNode.(neo4j.Node)
		toNode = bNode.(neo4j.Node)
	} else {
		fromNode = bNode.(neo4j.Node)
		toNode = aNode.(neo4j.Node)
	}

	fromPersonProps := fromNode.Props
	toPersonProps := toNode.Props

	// use the domain/profile id stored in node properties, not the internal Neo4j node id
	fromPropID := fromPersonProps["id"].(int64)
	toPropID := toPersonProps["id"].(int64)

	relation := domain.Relation{
		FromID:          fromPropID,
		FromProfileName: fromPersonProps["name"].(string),
		ToID:            toPropID,
		ToProfileName:   toPersonProps["name"].(string),
		Type:            domain.RelationType(relationProps["type"].(string)),
		Status:          domain.RelationStatus(relationProps["status"].(string)),
	}
	return &relation, nil
}
func (r *Neo4jRelationRepository) GetAllRelationsByFromId(ctx context.Context, fromId int64, offset int64, limit int64) ([]domain.Relation, error) {
	params := map[string]any{
		"fromId": fromId,
		"offset": offset,
		"limit":  limit,
	}
	query := `
		MATCH (fromPerson:Profile {id: $fromId})-[r:Relation]-(toPerson:Profile)
		RETURN r, toPerson, fromPerson
		ORDER BY toPerson.id, elementId(r)
		SKIP $offset LIMIT $limit`
	result, err := neo4j.ExecuteQuery(ctx, r.driver, query, params, neo4j.EagerResultTransformer)
	if err != nil {
		return nil, err
	}
	relations := make([]domain.Relation, 0)
	for _, record := range result.Records {
		relationNode, _ := record.Get("r")
		toPersonNode, _ := record.Get("toPerson")
		fromPersonNode, _ := record.Get("fromPerson")
		fromPersonProps := fromPersonNode.(neo4j.Node).Props
		relationProps := relationNode.(neo4j.Relationship).Props
		toPersonProps := toPersonNode.(neo4j.Node).Props
		relation := domain.Relation{
			FromID:          fromId,
			FromProfileName: fromPersonProps["name"].(string),
			ToID:            toPersonProps["id"].(int64),
			ToProfileName:   toPersonProps["name"].(string),
			Type:            domain.RelationType(relationProps["type"].(string)),
			Status:          domain.RelationStatus(relationProps["status"].(string)),
		}
		relations = append(relations, relation)
	}
	return relations, nil
}

func (r Neo4jRelationRepository) AcceptRelation(ctx context.Context, fromId int64, toId int64) error {
	return r.decidePendingRelation(ctx, fromId, toId, domain.RelationStatusAccepted, false, false)
}

func (r *Neo4jRelationRepository) RejectRelation(ctx context.Context, fromId int64, toId int64) error {
	return r.decidePendingRelation(ctx, fromId, toId, domain.RelationStatusRejected, true, false)
}

func (r *Neo4jRelationRepository) CancelRelation(ctx context.Context, fromId int64, toId int64) error {
	return r.decidePendingRelation(ctx, fromId, toId, "", true, true)
}

// Serialize decisions on the sender before matching the directed edge. The
// sender survives a cancellation, so a waiting accept/reject can observe that
// the edge disappeared instead of trying to acquire a lock on a deleted edge.
// The relationship lock still protects its state check. These temporary writes
// hold locks until commit, and do not persist any new properties.
func (r Neo4jRelationRepository) decidePendingRelation(ctx context.Context, fromId, toId int64, status domain.RelationStatus, friendOnly, remove bool) error {
	params := map[string]any{
		"fromId":     fromId,
		"toId":       toId,
		"status":     string(status),
		"friendOnly": friendOnly,
	}
	query := `
		MATCH (fromPerson:Profile {id: $fromId})
		SET fromPerson._relation_decision_lock = true
		REMOVE fromPerson._relation_decision_lock
		WITH fromPerson
		MATCH (fromPerson)-[r:Relation]->(toPerson:Profile {id: $toId})
		SET r._decision_lock = true
		REMOVE r._decision_lock
		WITH r
		WHERE r.status = 'PENDING' AND (NOT $friendOnly OR r.type = 'FRIEND')
	`
	if remove {
		query += "DELETE r RETURN 1"
	} else {
		query += "SET r.status = $status RETURN 1"
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, query, params, neo4j.EagerResultTransformer)
	if err != nil {
		return err
	}
	if len(result.Records) == 0 {
		return domain.ErrNoPendingRelation
	}
	return nil
}

// Lock the pair in canonical profile-ID order before matching its edge. This
// coordinates both callers and the original sender's pending decisions, and
// keeps a repeated removal from writing to an edge already deleted.
func (r *Neo4jRelationRepository) Unfriend(ctx context.Context, fromId int64, toId int64) error {
	if fromId == toId {
		return domain.ErrNoAcceptedFriendship
	}
	firstID, secondID := fromId, toId
	if firstID > secondID {
		firstID, secondID = secondID, firstID
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, `
		MATCH (first:Profile {id: $firstId})
		SET first._relation_decision_lock = true
		REMOVE first._relation_decision_lock
		WITH first
		MATCH (second:Profile {id: $secondId})
		SET second._relation_decision_lock = true
		REMOVE second._relation_decision_lock
		WITH first, second
		MATCH (first)-[r:Relation]-(second)
		SET r._decision_lock = true
		REMOVE r._decision_lock
		WITH r
		WHERE r.type = 'FRIEND' AND r.status = 'ACCEPTED'
		DELETE r
		RETURN 1`, map[string]any{"firstId": firstID, "secondId": secondID}, neo4j.EagerResultTransformer)
	if err != nil {
		return err
	}
	if len(result.Records) == 0 {
		return domain.ErrNoAcceptedFriendship
	}
	return nil
}

func (r *Neo4jRelationRepository) GetAllRelationPendingByFromId(ctx context.Context, fromId int64) ([]domain.Relation, error) {
	params := map[string]any{
		"fromId": fromId,
	}
	result, err := neo4j.ExecuteQuery(ctx, r.driver, "MATCH (fromPerson:Profile)-[r:Relation {status: 'PENDING'}]->(toPerson:Profile{id: $fromId}) RETURN r, fromPerson, toPerson", params, neo4j.EagerResultTransformer)
	if err != nil {
		return nil, err
	}
	relations := make([]domain.Relation, 0)
	print(result.Records)
	for _, record := range result.Records {
		relationNode, _ := record.Get("r")
		fromPersonNode, _ := record.Get("fromPerson")
		toPersonNode, _ := record.Get("toPerson")
		relationProps := relationNode.(neo4j.Relationship).Props
		fromPersonProps := fromPersonNode.(neo4j.Node).Props
		toPersonProps := toPersonNode.(neo4j.Node).Props
		relation := domain.Relation{
			FromID:          fromPersonProps["id"].(int64),
			FromProfileName: fromPersonProps["name"].(string),
			ToID:            fromId,
			ToProfileName:   toPersonProps["name"].(string),
			Type:            domain.RelationType(relationProps["type"].(string)),
			Status:          domain.RelationStatus(relationProps["status"].(string)),
		}
		relations = append(relations, relation)
	}
	return relations, nil
}

func (r *Neo4jRelationRepository) JaccardIndexByProfileId(ctx context.Context, profileID int64) ([]recommendation.Recommendation, error) {
	params := map[string]any{
		"id": profileID,
	}

	query := `MATCH (p1:Profile {id: $id})-[r:Relation {type:"FRIEND", status:"ACCEPTED"}]-(p2:Profile)
WITH p1, COLLECT(p2.id) AS friends_p1

MATCH (p3:Profile)
WHERE p3.id <> p1.id
AND NOT EXISTS {
  MATCH (p1)-[r_check:Relation]-(p3)
  WHERE r_check.type IN ["FRIEND", "BLOCKED"]
}

MATCH (p3)-[r:Relation {type:"FRIEND", status:"ACCEPTED"}]-(p4:Profile)
WITH p1, p3, friends_p1, COLLECT(p4.id) AS friends_p3

WITH 
    p3,
    friends_p1,
    friends_p3,
    [x IN friends_p1 WHERE x IN friends_p3] AS inter,
    (friends_p1 + [x IN friends_p3 WHERE NOT x IN friends_p1]) AS uni

WHERE SIZE(uni) > 0 

RETURN 
    p3.id AS recommended_profile,
    (SIZE(inter) * 1.0 / SIZE(uni)) AS jaccard_friend,
	p3.name AS profile_name
ORDER BY jaccard_friend DESC
LIMIT 20`

	result, err := neo4j.ExecuteQuery(ctx, r.driver, query, params, neo4j.EagerResultTransformer)

	if err != nil {
		return nil, err
	}

	records := result.Records
	jaccardIndices := make([]recommendation.Recommendation, 0, len(records))
	for _, record := range records {
		jaccardIndex := record.Values[1].(float64)
		recommendedProfileID := record.Values[0].(int64)
		name := record.Values[2].(string)
		jaccardInde := recommendation.Recommendation{
			ID:    recommendedProfileID,
			Score: jaccardIndex,
			Name:  name,
		}
		jaccardIndices = append(jaccardIndices, jaccardInde)
	}
	return jaccardIndices, nil
}

func (r *Neo4jRelationRepository) CountRelationsByFromId(ctx context.Context, fromId int64) (int64, error) {
	params := map[string]any{
		"fromId": fromId,
	}
	query := "MATCH (:Profile {id: $fromId})-[r:Relation]-(:Profile) RETURN count(r) AS total"
	result, err := neo4j.ExecuteQuery(ctx, r.driver, query, params, neo4j.EagerResultTransformer)
	if err != nil {
		return 0, err
	}

	if len(result.Records) == 0 {
		return 0, nil
	}
	v, ok := result.Records[0].Get("total")
	if !ok || v == nil {
		return 0, nil
	}
	return v.(int64), nil
}
