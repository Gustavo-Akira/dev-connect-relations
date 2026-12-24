package relation

import (
	"context"
	"devconnectrelations/internal/domain/recommendation"
	"errors"
)

// ErrNoPendingRelation indicates that no eligible request could be transitioned.
var ErrNoPendingRelation = errors.New("no pending relation found in the correct direction")

// ErrNoAcceptedFriendship indicates that no accepted FRIEND edge exists for the pair.
var ErrNoAcceptedFriendship = errors.New("no accepted friendship found")

type RelationsRepository interface {
	CreateRelation(context context.Context, relation Relation) (Relation, error)
	GetAllRelationsByFromId(ctx context.Context, fromId int64, offset int64, limit int64) ([]Relation, error)
	AcceptRelation(ctx context.Context, fromId int64, toId int64) error
	RejectRelation(ctx context.Context, fromId int64, toId int64) error
	CancelRelation(ctx context.Context, fromId int64, toId int64) error
	Unfriend(ctx context.Context, fromId int64, toId int64) error
	GetAllRelationPendingByFromId(ctx context.Context, fromId int64) ([]Relation, error)
	JaccardIndexByProfileId(ctx context.Context, profileID int64) ([]recommendation.Recommendation, error)
	CountRelationsByFromId(ctx context.Context, fromId int64) (int64, error)
	GetRelationByFromIdAndToId(ctx context.Context, fromId int64, toId int64) (*Relation, error)
}
