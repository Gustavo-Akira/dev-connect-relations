package main

import (
	"devconnectrelations/internal/adapters/inbound/middlewares"
	"devconnectrelations/internal/domain/profile_relation/relation"
	"devconnectrelations/internal/tests"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
)

// Only the external authentication service is substituted. The auth middleware
// and setRelation register the same routes as the application entry point.
type rejectTestAuth struct{}

func (rejectTestAuth) GetProfile(token string) (*int64, error) {
	id, err := strconv.ParseInt(token, 10, 64)
	return &id, err
}

func rejectTestRouter(driver neo4j.DriverWithContext) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middlewares.NewAuthMiddleware(rejectTestAuth{}).Handler())
	setRelation(router, driver)
	return router
}

func relationRequest(router *gin.Engine, action string, from, to, actor int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/relation/%s/%d/%d", action, from, to), nil)
	if actor != 0 {
		req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(actor, 10)})
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRejectRelationRouteRequiresRecipient(t *testing.T) {
	router := rejectTestRouter(nil)
	// A nil driver makes accidental access to persistence fail the test.
	require.Equal(t, http.StatusUnauthorized, relationRequest(router, "reject", 1, 2, 0).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "reject", 1, 2, 1).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "reject", 1, 2, 3).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "reject", 0, 2, 2).Code)
	req := httptest.NewRequest(http.MethodPatch, "/relation/reject/not-int/2", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestRejectRelationThroughAPI(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	ctx := t.Context()
	const (
		from int64 = 2147483648
		to   int64 = 2147483649
	)
	_, err := neo4j.ExecuteQuery(ctx, driver, `
		CREATE (a:Profile {id: $from, name: 'Sender'}),
		       (b:Profile {id: $to, name: 'Recipient'}),
		       (c:Profile {id: $to+1, name: 'Friend'}),
		       (d:Profile {id: $to+2, name: 'Blocked'}),
		       (e:Profile {id: $to+3, name: 'Follower'}),
		       (f:Profile {id: $to+4, name: 'Reverse'}),
		       (g:Profile {id: $to+5, name: 'Concurrent'})
		CREATE (a)-[:Relation {type:'FRIEND',status:'PENDING'}]->(b),
		       (c)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(b),
		       (d)-[:Relation {type:'BLOCK',status:'ACCEPTED'}]->(b),
		       (e)-[:Relation {type:'FOLLOW',status:'PENDING'}]->(b),
		       (b)-[:Relation {type:'FRIEND',status:'PENDING'}]->(f),
		       (g)-[:Relation {type:'FRIEND',status:'PENDING'}]->(b)`,
		map[string]any{"from": from, "to": to}, neo4j.EagerResultTransformer)
	require.NoError(t, err)

	assertRelation := func(from, to int64, kind, status string) {
		t.Helper()
		result, err := neo4j.ExecuteQuery(ctx, driver, `
			MATCH (a:Profile {id:$from})-[r:Relation]->(b:Profile {id:$to})
			RETURN r.type, r.status`, map[string]any{"from": from, "to": to}, neo4j.EagerResultTransformer)
		require.NoError(t, err)
		require.Len(t, result.Records, 1)
		require.Equal(t, []any{kind, status}, result.Records[0].Values)
	}
	require.Equal(t, http.StatusForbidden, relationRequest(router, "reject", from, to, to+1).Code)
	assertRelation(from, to, "FRIEND", "PENDING")
	require.Equal(t, http.StatusNoContent, relationRequest(router, "reject", from, to, to).Code)
	assertRelation(from, to, "FRIEND", "REJECTED")

	// The existing pending endpoint must no longer expose the rejected request.
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/relation/pending/%d", to), nil)
	req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(to, 10)})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var pending struct{ Relations []relation.Relation }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &pending))
	require.Len(t, pending.Relations, 2)
	for _, item := range pending.Relations {
		require.NotEqual(t, from, item.FromID)
		require.Equal(t, relation.RelationStatusPending, item.Status)
	}

	// Repetition, accepted friends, blocks, wrong type and reverse direction
	// cannot be turned into a rejected friendship.
	require.Equal(t, http.StatusConflict, relationRequest(router, "reject", from, to, to).Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "reject", to+1, to, to).Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "reject", to+2, to, to).Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "reject", to+3, to, to).Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "reject", to+4, to, to).Code)
	assertRelation(from, to, "FRIEND", "REJECTED")
	assertRelation(to+1, to, "FRIEND", "ACCEPTED")
	assertRelation(to+2, to, "BLOCK", "ACCEPTED")
	assertRelation(to+3, to, "FOLLOW", "PENDING")
	assertRelation(to, to+4, "FRIEND", "PENDING")

	// A pair of competing decisions may complete in either order but must not
	// both succeed. This protects the new action from a simultaneous accept.
	out := make(chan struct {
		action string
		code   int
	}, 2)
	start := make(chan struct{})
	for _, action := range []string{"accept", "reject"} {
		go func(action string) {
			<-start
			out <- struct {
				action string
				code   int
			}{action, relationRequest(router, action, to+5, to, to).Code}
		}(action)
	}
	close(start)
	successes, finalStatus := 0, ""
	for range 2 {
		res := <-out
		switch {
		case res.action == "accept" && res.code == http.StatusOK:
			successes++
			finalStatus = "ACCEPTED"
		case res.action == "reject" && res.code == http.StatusNoContent:
			successes++
			finalStatus = "REJECTED"
		case res.action == "accept":
			require.Equal(t, http.StatusInternalServerError, res.code) // existing contract
		case res.action == "reject":
			require.Equal(t, http.StatusConflict, res.code)
		}
	}
	require.Equal(t, 1, successes)
	assertRelation(to+5, to, "FRIEND", finalStatus)
}
