package stackrelation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"devconnectrelations/internal/domain/profile_relation/stack"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type exactNameRepository struct {
	stack.StackRelationRepository
	relations map[stack.StackRelation]struct{}
}

func (r *exactNameRepository) CreateStackRelation(_ context.Context, relation *stack.StackRelation) (*stack.StackRelation, error) {
	r.relations[*relation] = struct{}{}
	return relation, nil
}

func (r *exactNameRepository) DeleteStackRelation(_ context.Context, name string, profileID int64) error {
	delete(r.relations, stack.StackRelation{StackName: name, ProfileID: profileID})
	return nil
}

func TestStackRelationDeleteAcceptsSameNameAsCreate(t *testing.T) {
	repo := &exactNameRepository{relations: make(map[stack.StackRelation]struct{})}
	controller := CreateNewStackRelationController(stack.CreateStackRelationService(repo))
	router := gin.New()
	router.POST("/stack-relation", controller.CreateStackRelation)
	router.DELETE("/stack-relation", controller.DeleteStackRelation)

	request := func(method string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/stack-relation", strings.NewReader(`{"stack_name":"Go","profile_id":12}`))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	require.Equal(t, http.StatusCreated, request(http.MethodPost).Code)
	require.Contains(t, repo.relations, stack.StackRelation{StackName: "go", ProfileID: 12})
	require.Equal(t, http.StatusOK, request(http.MethodDelete).Code)
	require.Empty(t, repo.relations)
}
