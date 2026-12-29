package usecase

import (
	"context"
	"fmt"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

func TestRankCandidates_IdenticalRatings_DistanceTiebreak(t *testing.T) {
	workers := []domain.WorkerInfo{
		{ID: "w1", Name: "A", Skills: []string{"plumbing"}},
		{ID: "w2", Name: "B", Skills: []string{"plumbing"}},
	}
	ratings := &fakeRatingProvider{ratings: map[string]float64{"w1": 4.8, "w2": 4.8}}
	geo := &fakeGeoProvider{distances: map[[2]string]float64{{"Moscow", "Moscow"}: 0, {"Moscow", "SPb"}: 12}}
	uc := &MatchingUseCase{ratings: ratings, geo: geo}
	candidates, err := uc.RankCandidates(workers, "Moscow")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if candidates[0].WorkerID != "w1" {
		t.Fatalf("expected nearest worker w1 first, got %s", candidates[0].WorkerID)
	}
}

func TestRankCandidates_GeoError_FallbackToRatingOrder(t *testing.T) {
	workers := []domain.WorkerInfo{
		{ID: "w1", Name: "A", Skills: []string{"plumbing"}},
		{ID: "w2", Name: "B", Skills: []string{"plumbing"}},
	}
	ratings := &fakeRatingProvider{ratings: map[string]float64{"w1": 4.8, "w2": 4.9}}
	geo := &fakeGeoProvider{err: true}
	uc := &MatchingUseCase{ratings: ratings, geo: geo}
	candidates, err := uc.RankCandidates(workers, "Moscow")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if candidates[0].WorkerID != "w2" {
		t.Fatalf("expected rating order preserved (w2 first), got %s", candidates[0].WorkerID)
	}
}

type fakeRatingProvider struct {
	ratings map[string]float64
}

func (f *fakeRatingProvider) GetAverageRating(_ context.Context, workerID string) (float64, error) {
	r, ok := f.ratings[workerID]
	if !ok {
		return 0, nil
	}
	return r, nil
}

type fakeGeoProvider struct {
	distances map[[2]string]float64
	err       bool
}

func (f *fakeGeoProvider) GetDistance(_ context.Context, from, to string) (float64, error) {
	if f.err {
		return 0, fmt.Errorf("geo unavailable")
	}
	return f.distances[[2]string{from, to}], nil
}
