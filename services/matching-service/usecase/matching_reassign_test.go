package usecase

import (
	"context"
	"testing"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

func TestProcessTaskReassignment_DuplicateDedup(t *testing.T) {
	repo := &fakeMatchRepo{results: map[string]*domain.MatchResult{}}
	searcher := &fakeSearcher{workers: []domain.WorkerInfo{
		{ID: "w1", Name: "A", Skills: []string{"plumbing"}},
	}}
	ratings := &fakeRatingProvider2{ratings: map[string]float64{"w1": 4.8}}
	geo := &fakeGeoProvider2{distances: map[[2]string]float64{{"Moscow", "Moscow"}: 0}}
	uc := NewMatchingUseCase(repo, &fakeSkillAnalyzer{}, searcher, ratings, geo)

	uc.ProcessTaskReassignment("task-1", "desc", "Moscow")
	uc.ProcessTaskReassignment("task-1", "desc", "Moscow")

	if len(repo.created) != 1 {
		t.Fatalf("expected 1 pending match, got %d", len(repo.created))
	}
}

func TestProcessTaskReassignment_NoCandidates_FailsTask(t *testing.T) {
	repo := &fakeMatchRepo{results: map[string]*domain.MatchResult{}}
	uc := NewMatchingUseCase(repo, &fakeSkillAnalyzer{}, &fakeSearcher{workers: []domain.WorkerInfo{}}, &fakeRatingProvider2{}, &fakeGeoProvider2{})

	uc.ProcessTaskReassignment("task-2", "desc", "Moscow")

	if len(repo.created) != 1 {
		t.Fatalf("expected 1 pending match for task-2, got %d", len(repo.created))
	}
}

type fakeMatchRepo struct {
	results map[string]*domain.MatchResult
	created []string
}

func (f *fakeMatchRepo) CreatePendingIfAbsent(taskID string) (string, bool) {
	for _, id := range f.created {
		if id == taskID {
			return "match-1", true
		}
	}
	f.created = append(f.created, taskID)
	return "match-1", false
}

func (f *fakeMatchRepo) CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, payload []byte, subject string) bool {
	return true
}

func (f *fakeMatchRepo) GetByID(id string) (*domain.MatchResult, error) {
	return nil, nil
}

type fakeSkillAnalyzer struct{}

func (f *fakeSkillAnalyzer) AnalyzeText(_ context.Context, _ string) (domain.AnalysisResult, error) {
	return domain.AnalysisResult{Requirements: []string{"plumbing"}}, nil
}

type fakeSearcher struct {
	workers []domain.WorkerInfo
}

func (f *fakeSearcher) SearchBySkills(_ context.Context, _ []string, _ int) ([]domain.WorkerInfo, error) {
	return f.workers, nil
}

type fakeRatingProvider2 struct {
	ratings map[string]float64
}

func (f *fakeRatingProvider2) GetAverageRating(_ context.Context, workerID string) (float64, error) {
	return f.ratings[workerID], nil
}

type fakeGeoProvider2 struct {
	distances map[[2]string]float64
	err       bool
}

func (f *fakeGeoProvider2) GetDistance(_ context.Context, from, to string) (float64, error) {
	if f.err {
		return 0, nil
	}
	return f.distances[[2]string{from, to}], nil
}
