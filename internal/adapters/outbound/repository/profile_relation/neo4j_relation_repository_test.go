package relation_test

import (
	relation_repo "devconnectrelations/internal/adapters/outbound/repository/profile_relation"
	usecases "devconnectrelations/internal/application/relations"
	"devconnectrelations/internal/tests"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCreateRelation(t *testing.T) {
	tests.SeedRelations(t, driver)
}

func TestProfileJaccardIndexByProfileId(t *testing.T) {
	tests.SeedRelations(t, driver)
	repo := relation_repo.NewNeo4jRelationRepository(driver)
	reccomendations, err := repo.JaccardIndexByProfileId(t.Context(), 1)
	if err != nil {
		t.Errorf("Error getting jaccard index: %v", err)
	}

	if len(reccomendations) == 0 {
		t.Errorf("Expected at least one recommendation, got none")
	}
	t.Logf("Reccomendations: %v", reccomendations)
}

func TestGetRelationsPagedUsesStableDatabasePages(t *testing.T) {
	ctx := t.Context()
	_, err := neo4j.ExecuteQuery(ctx, driver, `
		CREATE (owner:Profile {id: 1100, name: 'Owner'})
		WITH owner
		UNWIND range(1125, 1101, -1) AS id
		CREATE (owner)-[:Relation {type: 'FRIEND', status: 'ACCEPTED'}]->
		       (:Profile {id: id, name: 'Neighbor'})`, nil, neo4j.EagerResultTransformer)
	require.NoError(t, err)

	uc := usecases.GetRelationsPaged{Repo: relation_repo.NewNeo4jRelationRepository(driver)}
	ids := make([]int64, 0, 25)
	for page, size := range []int{20, 5, 0} {
		got, err := uc.Execute(ctx, usecases.GetRelationsPagedInput{FromID: 1100, Page: int64(page)})
		require.NoError(t, err)
		require.Len(t, got.Data, size)
		require.Equal(t, int64(25), got.TotalItems)
		require.Equal(t, int64(2), got.TotalPages)
		require.Equal(t, page == 0, got.HasNext)
		require.Equal(t, page > 0, got.HasPrevious)
		for _, rel := range got.Data {
			ids = append(ids, rel.ToID)
		}
	}
	for i, id := range ids {
		require.Equal(t, int64(1101+i), id)
	}
}

func TestGetRelationsPagedUnknownProfileReturnsEmptyPage(t *testing.T) {
	uc := usecases.GetRelationsPaged{Repo: relation_repo.NewNeo4jRelationRepository(driver)}
	got, err := uc.Execute(t.Context(), usecases.GetRelationsPagedInput{FromID: 2000})
	require.NoError(t, err)
	require.Empty(t, got.Data)
	require.Equal(t, int64(0), got.TotalItems)
	require.Equal(t, int64(0), got.TotalPages)
}
