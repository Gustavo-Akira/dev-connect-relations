package recommendation_test

import (
	"context"
	"devconnectrelations/internal/domain/recommendation"
	"errors"
	"testing"
)

type MockRecommendationAlgorithm struct{}

func (m *MockRecommendationAlgorithm) Run(ctx context.Context, weights []float64, profileId int64) ([]recommendation.AggregatedScore, error) {
	if profileId == 0 {
		return []recommendation.AggregatedScore{}, errors.New("invalid profile ID")
	}
	return []recommendation.AggregatedScore{
		{ID: 2, Score: 0.8},
		{ID: 3, Score: 0.6},
	}, nil
}

type readModelFunc func(context.Context, []recommendation.AggregatedScore) ([]recommendation.RecommendationReadModel, error)

func (f readModelFunc) EnrichRecommendations(ctx context.Context, scores []recommendation.AggregatedScore) ([]recommendation.RecommendationReadModel, error) {
	return f(ctx, scores)
}

func TestGetRecommendationByProfileId(t *testing.T) {
	service := &recommendation.RecommendationService{
		RecommendationAlgorithm: &MockRecommendationAlgorithm{},
		Read: readModelFunc(func(_ context.Context, scores []recommendation.AggregatedScore) ([]recommendation.RecommendationReadModel, error) {
			if len(scores) != 2 || scores[0].ID != 2 || scores[0].Score != 0.8 || scores[1].ID != 3 || scores[1].Score != 0.6 {
				t.Fatalf("expected enrichment of ranked scores, got %+v", scores)
			}
			return []recommendation.RecommendationReadModel{
				{ID: scores[0].ID, Score: scores[0].Score, City: "São Paulo"},
				{ID: scores[1].ID, Score: scores[1].Score},
			}, nil
		}),
	}
	recommendations, err := service.GetRecommendationByProfileId(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(recommendations) != 2 || recommendations[0].ID != 2 || recommendations[0].City != "São Paulo" || recommendations[1].ID != 3 {
		t.Fatalf("expected enriched recommendations in ranked order, got %+v", recommendations)
	}
}

func TestGetRecommendationByProfileId_EnrichmentError(t *testing.T) {
	failure := errors.New("enrichment unavailable")
	service := &recommendation.RecommendationService{
		RecommendationAlgorithm: &MockRecommendationAlgorithm{},
		Read: readModelFunc(func(context.Context, []recommendation.AggregatedScore) ([]recommendation.RecommendationReadModel, error) {
			return nil, failure
		}),
	}
	if _, err := service.GetRecommendationByProfileId(t.Context(), 1); !errors.Is(err, failure) {
		t.Fatalf("expected enrichment error, got %v", err)
	}
}

func TestGetRecommendationByProfileId_InvalidProfileID(t *testing.T) {
	mockAlgorithm := &MockRecommendationAlgorithm{}
	service := &recommendation.RecommendationService{
		RecommendationAlgorithm: mockAlgorithm,
	}
	profileID := int64(0)
	_, err := service.GetRecommendationByProfileId(context.Background(), profileID)
	if err == nil {
		t.Fatal("Expected error for invalid profile ID, got nil")
	}
	expectedErrorMessage := "invalid profile ID"
	if err.Error() != expectedErrorMessage {
		t.Errorf("Expected error message to be '%s', got '%s'", expectedErrorMessage, err.Error())
	}
}
