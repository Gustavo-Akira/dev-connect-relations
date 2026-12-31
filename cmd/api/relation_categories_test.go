package main

import (
	"devconnectrelations/internal/application/relations"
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

func categoryRequest(router *gin.Engine, path string, actor int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if actor != 0 {
		req.AddCookie(&http.Cookie{Name: "jwt", Value: strconv.FormatInt(actor, 10)})
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRelationCategoriesPrivateAndValidated(t *testing.T) {
	// No database: all unauthorized or malformed requests must stop before reading.
	router := rejectTestRouter(nil)
	for _, category := range []string{"incoming", "outgoing", "friends", "blocks"} {
		path := "/relation/categories/17/" + category
		for _, actor := range []int64{0, 42} {
			w := categoryRequest(router, path, actor)
			expected := http.StatusForbidden
			if actor == 0 {
				expected = http.StatusUnauthorized
			}
			require.Equal(t, expected, w.Code)
			require.NotContains(t, w.Body.String(), "Data")
			require.NotContains(t, w.Body.String(), "TotalItems")
		}
	}
	// Invalid cookies are stopped by the shared middleware (whose historical
	// error status is outside this change). No relation data may leak.
	req := httptest.NewRequest(http.MethodGet, "/relation/categories/17/incoming", nil)
	req.AddCookie(&http.Cookie{Name: "jwt", Value: "invalid"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.NotContains(t, w.Body.String(), "Data")
	require.NotContains(t, w.Body.String(), "TotalItems")
	require.Contains(t, w.Body.String(), "error")

	for _, path := range []string{
		"/relation/categories/17/unknown",
		"/relation/categories/0/friends",
		"/relation/categories/abc/friends",
		"/relation/categories/17/friends?page=-1",
		"/relation/categories/17/friends?page=abc",
		"/relation/categories/17/friends?page=9223372036854775807",
	} {
		require.Equal(t, http.StatusBadRequest, categoryRequest(router, path, 17).Code, path)
	}
}

func TestRelationCategoriesThroughAPI(t *testing.T) {
	driver, cleanup := tests.SetupNeo4j(t)
	defer cleanup()
	router := rejectTestRouter(driver)
	const owner int64 = 2147483648
	// Low-ID incoming, accepted, rejected, FOLLOW and block rows must not
	// consume slots in the 21-item outgoing pending list.
	_, err := neo4j.ExecuteQuery(t.Context(), driver, `
		CREATE (a:Profile {id:$owner,name:'Owner'}),
		       (b:Profile {id:1,name:'Sender'}),
		       (c:Profile {id:2,name:'Friend outgoing'}),
		       (d:Profile {id:3,name:'Friend incoming'}),
		       (e:Profile {id:4,name:'Rejected'}),
		       (f:Profile {id:5,name:'Follow'}),
		       (g:Profile {id:6,name:'Blocked by owner'}),
		       (h:Profile {id:7,name:'Blocked owner'})
		CREATE (b)-[:Relation {type:'FRIEND',status:'PENDING'}]->(a),
		       (a)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(c),
		       (d)-[:Relation {type:'FRIEND',status:'ACCEPTED'}]->(a),
		       (e)-[:Relation {type:'FRIEND',status:'REJECTED'}]->(a),
		       (f)-[:Relation {type:'FOLLOW',status:'PENDING'}]->(a),
		       (a)-[:Relation {type:'BLOCK',status:'ACCEPTED'}]->(g),
		       (h)-[:Relation {type:'BLOCK',status:'ACCEPTED'}]->(a)
		WITH a UNWIND range(40,20,-1) AS id
		CREATE (p:Profile {id:id,name:'Recipient '+toString(id)})
		CREATE (a)-[:Relation {type:'FRIEND',status:'PENDING'}]->(p)
	`, map[string]any{"owner": owner}, neo4j.EagerResultTransformer)
	require.NoError(t, err)

	read := func(category string, page int64) relations.CategoryPage {
		t.Helper()
		w := categoryRequest(router, fmt.Sprintf("/relation/categories/%d/%s?page=%d", owner, category, page), owner)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var result relations.CategoryPage
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.Equal(t, relations.Category(category), result.Category)
		require.Equal(t, page, result.Page)
		require.NotNil(t, result.Data)
		return result
	}
	incoming := read("incoming", 0)
	require.EqualValues(t, 1, incoming.TotalItems)
	require.Len(t, incoming.Data, 1)
	in := incoming.Data[0]
	require.EqualValues(t, 1, in.FromID)
	require.Equal(t, owner, in.ToID)
	require.EqualValues(t, 1, in.CounterpartID)
	require.Equal(t, "Sender", in.CounterpartName)

	friends := read("friends", 0)
	require.EqualValues(t, 2, friends.TotalItems)
	require.Len(t, friends.Data, 2)
	require.EqualValues(t, 2, friends.Data[0].CounterpartID)
	require.Equal(t, owner, friends.Data[0].FromID)
	require.EqualValues(t, 3, friends.Data[1].CounterpartID)
	require.Equal(t, owner, friends.Data[1].ToID)
	require.Equal(t, "Friend incoming", friends.Data[1].CounterpartName)
	for _, item := range friends.Data {
		require.Equal(t, "FRIEND", string(item.Type))
		require.Equal(t, "ACCEPTED", string(item.Status))
	}

	blocks := read("blocks", 0)
	require.EqualValues(t, 1, blocks.TotalItems)
	require.Len(t, blocks.Data, 1)
	require.EqualValues(t, 6, blocks.Data[0].CounterpartID)
	require.Equal(t, owner, blocks.Data[0].FromID)
	require.Equal(t, "BLOCK", string(blocks.Data[0].Type))

	first, second, empty := read("outgoing", 0), read("outgoing", 1), read("outgoing", 2)
	require.Len(t, first.Data, 20)
	require.Len(t, second.Data, 1)
	require.Empty(t, empty.Data)
	for _, result := range []relations.CategoryPage{first, second, empty} {
		require.EqualValues(t, 21, result.TotalItems)
		require.EqualValues(t, 2, result.TotalPages)
	}
	require.True(t, first.HasNext)
	require.False(t, first.HasPrevious)
	require.False(t, second.HasNext)
	require.True(t, second.HasPrevious)
	require.False(t, empty.HasNext)
	for i, item := range append(first.Data, second.Data...) {
		require.EqualValues(t, 20+i, item.CounterpartID)
		require.Equal(t, owner, item.FromID)
		require.Equal(t, item.ToID, item.CounterpartID)
		require.Equal(t, "FRIEND", string(item.Type))
		require.Equal(t, "PENDING", string(item.Status))
	}

	// Existing mutations are reflected in the categorized reads.
	require.Equal(t, http.StatusNoContent, relationRequest(router, "reject", 1, owner, owner).Code)
	require.Empty(t, read("incoming", 0).Data)
	require.EqualValues(t, 0, read("incoming", 0).TotalItems)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "cancel", owner, 20, owner).Code)
	require.EqualValues(t, 20, read("outgoing", 0).TotalItems)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unfriend", 3, owner, owner).Code)
	require.EqualValues(t, 1, read("friends", 0).TotalItems)
	require.Equal(t, http.StatusNoContent, relationRequest(router, "unblock", owner, 6, owner).Code)
	require.Empty(t, read("blocks", 0).Data)
	require.EqualValues(t, 0, read("blocks", 0).TotalItems)
}
