package relations

import (
	"context"
	"devconnectrelations/internal/domain/profile_relation/relation"
	"errors"
	"math"
)

type Category string

const (
	Incoming Category = "incoming"
	Outgoing Category = "outgoing"
	Friends  Category = "friends"
	Blocks   Category = "blocks"
)

var ErrInvalidCategory = errors.New("invalid relation category")

func (c Category) Valid() bool {
	switch c {
	case Incoming, Outgoing, Friends, Blocks:
		return true
	default:
		return false
	}
}

// CategoryReader is the read port for the categorized view. Both the count and
// the page must use the same category predicate before pagination.
type CategoryReader interface {
	ReadCategory(ctx context.Context, ownerID int64, category Category, offset, limit int64) ([]relation.Relation, int64, error)
}

type GetCategoryPage struct {
	Repo CategoryReader
}

type CategoryItem struct {
	relation.Relation
	CounterpartID   int64
	CounterpartName string
}

type CategoryPage struct {
	Category    Category
	Data        []CategoryItem
	Page        int64
	TotalItems  int64
	TotalPages  int64
	HasNext     bool
	HasPrevious bool
}

func (uc GetCategoryPage) Execute(ctx context.Context, ownerID int64, category Category, page int64) (*CategoryPage, error) {
	const limit int64 = 20
	if !category.Valid() {
		return nil, ErrInvalidCategory
	}
	if page < 0 || page > math.MaxInt64/limit {
		return nil, ErrInvalidPage
	}
	items, total, err := uc.Repo.ReadCategory(ctx, ownerID, category, page*limit, limit)
	if err != nil {
		return nil, err
	}
	data := make([]CategoryItem, 0, len(items))
	for _, item := range items {
		counterpartID, counterpartName := item.ToID, item.ToProfileName
		if item.ToID == ownerID {
			counterpartID, counterpartName = item.FromID, item.FromProfileName
		}
		data = append(data, CategoryItem{Relation: item, CounterpartID: counterpartID, CounterpartName: counterpartName})
	}
	totalPages := total / limit
	if total%limit != 0 {
		totalPages++
	}
	return &CategoryPage{
		Category: category, Data: data, Page: page, TotalItems: total,
		TotalPages: totalPages, HasNext: page+1 < totalPages, HasPrevious: page > 0,
	}, nil
}
