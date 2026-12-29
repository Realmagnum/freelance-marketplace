package usecase

import (
	"context"
	"errors"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/repository"
)

type stubAnalyzer struct{}

func (s *stubAnalyzer) AnalyzeText(ctx context.Context, text string) (domain.AnalysisResult, error) {
	return domain.AnalysisResult{Requirements: []string{"go"}}, nil
}

type stubSearcher struct {
	workers []domain.WorkerInfo
}

func (s *stubSearcher) SearchBySkills(ctx context.Context, skills []string, limit int) ([]domain.WorkerInfo, error) {
	return s.workers, nil
}

type stubRatings struct {
	scores map[string]float64
}

func (s *stubRatings) GetAverageRating(ctx context.Context, workerID string) (float64, error) {
	return s.scores[workerID], nil
}

type stubGeo struct {
	distances []float64
	err       error
}

func (s *stubGeo) GetDistancesBatch(ctx context.Context, fromCity string, toCities []string) ([]float64, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.distances, nil
}

// EC-1: Tie-breaker sorts identical-rating candidates by distance_km ascending.
func TestMatchingDistanceTieBreaker(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	uc := NewMatchingUseCase(
		repo,
		&stubAnalyzer{},
		&stubSearcher{workers: []domain.WorkerInfo{
			{ID: "w-far", Name: "Far Worker", City: "Kazan"},
			{ID: "w-near", Name: "Near Worker", City: "Khimki"},
		}},
		&stubRatings{scores: map[string]float64{"w-far": 4.8, "w-near": 4.8}},
	)
	uc.SetGeoProvider(&stubGeo{distances: []float64{800.0, 20.0}})

	matchID := uc.FindMatch("task-tie-1", "Need Go dev", "Moscow")
	res, err := repo.GetByID(matchID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if len(res.Candidates) != 2 || res.Candidates[0].WorkerID != "w-near" {
		t.Fatalf("expected w-near first, got %+v", res.Candidates)
	}
}

// EC-2: Geo-service error falls back to math.MaxFloat64 without failing matching.
func TestMatchingGeoErrorFallback(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	uc := NewMatchingUseCase(
		repo,
		&stubAnalyzer{},
		&stubSearcher{workers: []domain.WorkerInfo{
			{ID: "w-1", Name: "Worker 1", City: "Moscow"},
		}},
		&stubRatings{scores: map[string]float64{"w-1": 4.5}},
	)
	uc.SetGeoProvider(&stubGeo{err: errors.New("geo unavailable")})

	matchID := uc.FindMatch("task-geo-err", "Need Go dev", "Moscow")
	res, err := repo.GetByID(matchID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].WorkerID != "w-1" {
		t.Fatalf("expected w-1 despite geo error, got %+v", res.Candidates)
	}
}

// EC-3: Previously rejected workers are excluded from re-matching.
func TestMatchingExcludesRejectedWorkers(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	uc := NewMatchingUseCase(
		repo,
		&stubAnalyzer{},
		&stubSearcher{workers: []domain.WorkerInfo{
			{ID: "w-1", Name: "Worker 1", City: "Moscow"},
			{ID: "w-2", Name: "Worker 2", City: "Moscow"},
		}},
		&stubRatings{scores: map[string]float64{"w-1": 5.0, "w-2": 4.5}},
	)

	uc.ProcessOfferRejected("task-rej-1", "Need Go dev", "Moscow", 1, []string{"w-1"})
	res, err := repo.GetByID("match-1")
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].WorkerID != "w-2" {
		t.Fatalf("expected only w-2 after w-1 rejected, got %+v", res.Candidates)
	}
}
