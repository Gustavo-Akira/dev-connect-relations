package main

import (
	repository "devconnectrelations/internal/adapters/outbound/repository/profile_relation"
	usecases "devconnectrelations/internal/application/relations"
	"devconnectrelations/internal/domain/profile_relation/relation"
	"devconnectrelations/internal/tests"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
)

func TestUnfriendRouteRequiresParticipant(t *testing.T) {
	router := rejectTestRouter(nil)
	require.Equal(t, http.StatusUnauthorized, relationRequest(router, "unfriend", 1, 2, 0).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "unfriend", 1, 2, 3).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "unfriend", 0, 2, 1).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "unfriend", 1, 1, 1).Code)
	req := httptest.NewRequest(http.MethodPatch, "/relation/unfriend/1/not-int", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUnfriendThroughAPI(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	repo := repository.NewNeo4jRelationRepository(driver)
	ctx := t.Context()

	// The stored orientation is A→B in both fixtures, irrespective of who
	// requests removal. The recipient also has an unrelated accepted friendship.
	const from int64 = 5147483648
	const to int64 = from + 1
	_, err := neo4j.ExecuteQuery(ctx, driver, `
		CREATE (a:Profile {id:$from,name:'A'}),
		       (b:Profile {id:$to,name:'B'}),
		       (c:Profile {id:$to+1,name:'C'}),
		       (d:Profile {id:$to+2,name:'D'}),
		       (e:Profile {id:$to+3,name:'E'}),
		       (f:Profile {id:$to+4,name:'F'}),
		       (g:Profile {id:$to+5,name:'G'}),
		       (h:Profile {id:$to+6,name:'H'}),
		       (i:Profile {id:$to+7,name:'I'}),
		       (j:Profile {id:$to+8,name:'J'})
		CREATE (a)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(b),
		       (c)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(d),
		       (b)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(e),
		       (a)-[:Relation {type:'FRIEND',status:'PENDING'}]->(f),
		       (a)-[:Relation {type:'BLOCK',status:'ACCEPTED'}]->(g),
		       (a)-[:Relation {type:'FOLLOW',status:'ACCEPTED'}]->(h),
		       (i)-[:Relation {type:'FRIEND',status:'REJECTED'}]->(a),
		       (j)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(a)`,
		map[string]any{"from": from, "to": to}, neo4j.EagerResultTransformer)
	require.NoError(t, err)
	assertRelation := func(a, b int64, kind relation.RelationType, status relation.RelationStatus) {
		t.Helper()
		r, err := repo.GetRelationByFromIdAndToId(ctx, a, b)
		require.NoError(t, err)
		require.NotNil(t, r)
		require.Equal(t, a, r.FromID)
		require.Equal(t, b, r.ToID)
		require.Equal(t, kind, r.Type)
		require.Equal(t, status, r.Status)
	}
	listIDs := func(actor int64) []int64 {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/relation/%d", actor), nil)
		req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(actor, 10)})
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var result usecases.GetRelationsPagedOutput
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.EqualValues(t, len(result.Data), result.TotalItems)
		ids := make([]int64, 0, len(result.Data))
		for _, r := range result.Data {
			ids = append(ids, r.ToID)
		}
		return ids
	}
	assertGone := func(a, b int64) {
		t.Helper()
		stored, err := repo.GetRelationByFromIdAndToId(ctx, a, b)
		require.NoError(t, err)
		require.Nil(t, stored)
		for _, pair := range [][2]int64{{a, b}, {b, a}} {
			require.NotContains(t, listIDs(pair[0]), pair[1])
		}
	}
	require.Equal(t, http.StatusForbidden, relationRequest(router, "unfriend", from, to, to+1).Code)
	assertRelation(from, to, relation.RelationFriend, relation.RelationStatusAccepted)
	require.Contains(t, listIDs(from), to)
	require.Contains(t, listIDs(to), from)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unfriend", from, to, from).Code)
	assertGone(from, to)
	require.Equal(t, http.StatusConflict, relationRequest(router, "unfriend", from, to, to).Code)

	// D is the recipient of C→D; keep the stored orientation and call as D.
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unfriend", to+1, to+2, to+2).Code)
	assertGone(to+1, to+2)
	// The caller can also use its own profile as the first path parameter.
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unfriend", from, to+8, from).Code)
	assertGone(from, to+8)

	for _, other := range []int64{to + 4, to + 5, to + 6, to + 7} {
		require.Equal(t, http.StatusConflict, relationRequest(router, "unfriend", from, other, from).Code)
	}
	assertRelation(from, to+4, relation.RelationFriend, relation.RelationStatusPending)
	assertRelation(from, to+5, relation.RelationBlock, relation.RelationStatusAccepted)
	assertRelation(from, to+6, relation.RelationFollow, relation.RelationStatusAccepted)
	assertRelation(to+7, from, relation.RelationFriend, relation.RelationStatusRejected)
	assertRelation(to, to+3, relation.RelationFriend, relation.RelationStatusAccepted)
}

func TestUnfriendConcurrentParticipants(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	repo := repository.NewNeo4jRelationRepository(driver)
	ctx := t.Context()
	for i := int64(0); i < 12; i++ {
		a := int64(6147483648) + 2*i
		b := a + 1
		_, err := neo4j.ExecuteQuery(ctx, driver, `
			CREATE (a:Profile {id:$a,name:'A'}),(b:Profile {id:$b,name:'B'})
			CREATE (a)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(b)`,
			map[string]any{"a": a, "b": b}, neo4j.EagerResultTransformer)
		require.NoError(t, err)
		start := make(chan struct{})
		codes := make(chan int, 2)
		go func() { <-start; codes <- relationRequest(router, "unfriend", a, b, a).Code }()
		go func() { <-start; codes <- relationRequest(router, "unfriend", b, a, b).Code }()
		close(start)
		require.ElementsMatch(t, []int{http.StatusNoContent, http.StatusConflict}, []int{<-codes, <-codes})
		stored, err := repo.GetRelationByFromIdAndToId(ctx, a, b)
		require.NoError(t, err)
		require.Nil(t, stored)
	}
}
