package main

import (
	repository "devconnectrelations/internal/adapters/outbound/repository/profile_relation"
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

func TestCancelRelationRouteRequiresSender(t *testing.T) {
	router := rejectTestRouter(nil)
	require.Equal(t, http.StatusUnauthorized, relationRequest(router, "cancel", 1, 2, 0).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "cancel", 1, 2, 2).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "cancel", 1, 2, 3).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "cancel", 0, 2, 1).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "cancel", 1, 1, 1).Code)
	req := httptest.NewRequest(http.MethodPatch, "/relation/cancel/1/not-int", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCancelRelationThroughAPI(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	repo := repository.NewNeo4jRelationRepository(driver)
	ctx := t.Context()
	const from int64 = 3147483648
	const to int64 = from + 1
	_, err := neo4j.ExecuteQuery(ctx, driver, `
		CREATE (a:Profile {id:$from,name:'Sender'}),
		       (b:Profile {id:$to,name:'Recipient'}),
		       (c:Profile {id:$to+1,name:'Accepted'}),
		       (d:Profile {id:$to+2,name:'Blocked'}),
		       (e:Profile {id:$to+3,name:'Follower'}),
		       (f:Profile {id:$to+4,name:'Reverse'}),
		       (g:Profile {id:$to+5,name:'Rejected'})
		CREATE (a)-[:Relation {type:'FRIEND',status:'PENDING'}]->(b),
		       (a)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(c),
		       (a)-[:Relation {type:'BLOCK',status:'ACCEPTED'}]->(d),
		       (a)-[:Relation {type:'FOLLOW',status:'PENDING'}]->(e),
		       (f)-[:Relation {type:'FRIEND',status:'PENDING'}]->(a),
		       (a)-[:Relation {type:'FRIEND',status:'REJECTED'}]->(g)`,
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
	require.Equal(t, http.StatusForbidden, relationRequest(router, "cancel", from, to, to).Code)
	assertRelation(from, to, relation.RelationFriend, relation.RelationStatusPending)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "cancel", from, to, from).Code)
	// Both profiles' relationship reads no longer contain the canceled edge.
	for _, id := range []int64{from, to} {
		all, err := repo.GetAllRelationsByFromId(ctx, id, 0, 20)
		require.NoError(t, err)
		other := to
		if id == to {
			other = from
		}
		for _, r := range all {
			require.NotEqual(t, other, r.ToID)
		}
	}
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/relation/pending/%d", to), nil)
	req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(to, 10)})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var pending struct{ Relations []relation.Relation }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &pending))
	require.Empty(t, pending.Relations)
	require.Equal(t, http.StatusConflict, relationRequest(router, "cancel", from, to, from).Code)
	// An accept after cancellation must fail for the domain reason, not a DB error.
	require.ErrorIs(t, repo.AcceptRelation(ctx, from, to), relation.ErrNoPendingRelation)
	for _, other := range []int64{to + 1, to + 2, to + 3, to + 4, to + 5} {
		require.Equal(t, http.StatusConflict, relationRequest(router, "cancel", from, other, from).Code)
	}
	assertRelation(from, to+1, relation.RelationFriend, relation.RelationStatusAccepted)
	assertRelation(from, to+2, relation.RelationBlock, relation.RelationStatusAccepted)
	assertRelation(from, to+3, relation.RelationFollow, relation.RelationStatusPending)
	assertRelation(to+4, from, relation.RelationFriend, relation.RelationStatusPending)
	assertRelation(from, to+5, relation.RelationFriend, relation.RelationStatusRejected)
}

func TestCancelRelationAndAcceptConcurrent(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	repo := repository.NewNeo4jRelationRepository(driver)
	ctx := t.Context()
	// Repeat on distinct pairs to exercise both possible scheduling orders.
	for i := int64(0); i < 12; i++ {
		from := int64(4147483648) + 2*i
		to := from + 1
		_, err := neo4j.ExecuteQuery(ctx, driver, `
			CREATE (a:Profile {id:$from,name:'Sender'}), (b:Profile {id:$to,name:'Recipient'})
			CREATE (a)-[:Relation {type:'FRIEND',status:'PENDING'}]->(b)`,
			map[string]any{"from": from, "to": to}, neo4j.EagerResultTransformer)
		require.NoError(t, err)
		start := make(chan struct{})
		canceled := make(chan *httptest.ResponseRecorder, 1)
		accepted := make(chan *httptest.ResponseRecorder, 1)
		go func() { <-start; canceled <- relationRequest(router, "cancel", from, to, from) }()
		go func() { <-start; accepted <- relationRequest(router, "accept", from, to, to) }()
		close(start)
		cancel, accept := <-canceled, <-accepted
		stored, err := repo.GetRelationByFromIdAndToId(ctx, from, to)
		require.NoError(t, err)
		if cancel.Code == http.StatusNoContent {
			require.Equal(t, http.StatusInternalServerError, accept.Code) // legacy accept contract
			require.Contains(t, accept.Body.String(), relation.ErrNoPendingRelation.Error())
			require.Nil(t, stored)
		} else {
			require.Equal(t, http.StatusConflict, cancel.Code)
			require.Equal(t, http.StatusOK, accept.Code)
			require.NotNil(t, stored)
			require.Equal(t, relation.RelationStatusAccepted, stored.Status)
		}
	}
}
