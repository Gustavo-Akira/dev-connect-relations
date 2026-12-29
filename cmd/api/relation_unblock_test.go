package main

import (
	"devconnectrelations/internal/tests"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/neo4j/neo4j-go-driver/v5/neo4j"
	"github.com/stretchr/testify/require"
)

func postRelation(router *gin.Engine, from, to int64, kind string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/relation", strings.NewReader(fmt.Sprintf(
		`{"fromId":%d,"targetId":%d,"relationType":%q}`, from, to, kind)))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(from, 10)})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func seedBlockPair(t *testing.T, driver neo4j.DriverWithContext, a, b int64) {
	t.Helper()
	_, err := neo4j.ExecuteQuery(t.Context(), driver, `
        CREATE (:Profile {id:$a,name:'A'}),(:Profile {id:$b,name:'B'})`,
		map[string]any{"a": a, "b": b}, neo4j.EagerResultTransformer)
	require.NoError(t, err)
}

func assertBlockPair(t *testing.T, driver neo4j.DriverWithContext, a, b int64, kind, status string) {
	t.Helper()
	result, err := neo4j.ExecuteQuery(t.Context(), driver, `
        MATCH (a:Profile {id:$a})-[r:Relation]-(b:Profile {id:$b})
        RETURN startNode(r).id, endNode(r).id, r.type, r.status`,
		map[string]any{"a": a, "b": b}, neo4j.EagerResultTransformer)
	require.NoError(t, err)
	if kind == "" {
		require.Empty(t, result.Records)
		return
	}
	require.Len(t, result.Records, 1)
	require.Equal(t, []any{a, b, kind, status}, result.Records[0].Values)
}

func TestUnblockRouteRequiresOwner(t *testing.T) {
	router := rejectTestRouter(nil)
	require.Equal(t, http.StatusUnauthorized, relationRequest(router, "unblock", 1, 2, 0).Code)
	require.Equal(t, http.StatusForbidden, relationRequest(router, "unblock", 1, 2, 2).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "unblock", 0, 2, 1).Code)
	require.Equal(t, http.StatusBadRequest, relationRequest(router, "unblock", 1, 1, 1).Code)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, "/relation/unblock/1/no-id", nil))
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUnblockPreservesOwnerAndOtherRelations(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	const a int64 = 7147483648
	const b int64 = a + 1
	seedBlockPair(t, driver, a, b)
	require.Equal(t, http.StatusCreated, postRelation(router, b, a, "FRIEND").Code)
	require.Equal(t, http.StatusOK, relationRequest(router, "accept", b, a, a).Code)
	assertBlockPair(t, driver, b, a, "FRIEND", "ACCEPTED")
	require.Equal(t, http.StatusCreated, postRelation(router, a, b, "BLOCK").Code)
	assertBlockPair(t, driver, a, b, "BLOCK", "ACCEPTED")

	for _, pair := range [][2]int64{{a, b}, {b, a}} {
		require.Equal(t, http.StatusConflict, postRelation(router, pair[0], pair[1], "FRIEND").Code)
		require.Equal(t, http.StatusConflict, postRelation(router, pair[0], pair[1], "FOLLOW").Code)
		require.Equal(t, http.StatusInternalServerError, relationRequest(router, "accept", pair[0], pair[1], pair[1]).Code)
		assertBlockPair(t, driver, a, b, "BLOCK", "ACCEPTED")
	}
	require.Equal(t, http.StatusConflict, postRelation(router, b, a, "BLOCK").Code)
	require.Equal(t, http.StatusCreated, postRelation(router, a, b, "BLOCK").Code)
	assertBlockPair(t, driver, a, b, "BLOCK", "ACCEPTED")

	require.Equal(t, http.StatusForbidden, relationRequest(router, "unblock", a, b, b).Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "unblock", b, a, b).Code)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unblock", a, b, a).Code)
	assertBlockPair(t, driver, a, b, "", "") // No previous friendship is restored.
	require.Equal(t, http.StatusConflict, relationRequest(router, "unblock", a, b, a).Code)
	require.Equal(t, http.StatusCreated, postRelation(router, b, a, "FRIEND").Code)
	require.Equal(t, http.StatusConflict, relationRequest(router, "unblock", a, b, a).Code)
	assertBlockPair(t, driver, b, a, "FRIEND", "PENDING")
}

func TestUnblockBlockAndInviteRace(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	for i := int64(0); i < 12; i++ {
		a := int64(8147483648) + 2*i
		b := a + 1
		// Cover both canonical ID orders for the blocker.
		if i%2 == 1 {
			a, b = b, a
		}
		seedBlockPair(t, driver, a, b)
		start := make(chan struct{})
		block, invite := make(chan int, 1), make(chan int, 1)
		go func() { <-start; block <- postRelation(router, a, b, "BLOCK").Code }()
		go func() { <-start; invite <- postRelation(router, b, a, "FRIEND").Code }()
		close(start)
		require.Equal(t, http.StatusCreated, <-block)
		require.Contains(t, []int{http.StatusCreated, http.StatusConflict}, <-invite)
		assertBlockPair(t, driver, a, b, "BLOCK", "ACCEPTED")
	}
}

func TestUnblockBlockAndAcceptRace(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	for i := int64(0); i < 12; i++ {
		a := int64(9147483648) + 2*i
		b := a + 1
		if i%2 == 1 {
			a, b = b, a
		}
		seedBlockPair(t, driver, a, b)
		// A previously requested friendship; B can either accept or block A.
		require.Equal(t, http.StatusCreated, postRelation(router, a, b, "FRIEND").Code)
		start := make(chan struct{})
		block, accept := make(chan int, 1), make(chan int, 1)
		go func() { <-start; block <- postRelation(router, b, a, "BLOCK").Code }()
		go func() { <-start; accept <- relationRequest(router, "accept", a, b, b).Code }()
		close(start)
		require.Equal(t, http.StatusCreated, <-block)
		require.Contains(t, []int{http.StatusOK, http.StatusInternalServerError}, <-accept)
		assertBlockPair(t, driver, b, a, "BLOCK", "ACCEPTED")
	}
}
