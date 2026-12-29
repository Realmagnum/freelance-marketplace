package usecase

import (
	"context"
	"encoding/json"
	"log"
	"sort"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

const (
	searchBySkillsLimit   = 10
	natsSubjectMatchFound = "match.found"
)

type MatchRepository interface {
	CreatePendingIfAbsent(taskID string) (matchID string, alreadyCompleted bool)
	CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, payload []byte, subject string) bool
	GetByID(id string) (*domain.MatchResult, error)
}

type SkillAnalyzer interface {
	AnalyzeText(ctx context.Context, text string) (domain.AnalysisResult, error)
}

type WorkerSearcher interface {
	SearchBySkills(ctx context.Context, skills []string, limit int) ([]domain.WorkerInfo, error)
}

type RatingProvider interface {
	GetAverageRating(ctx context.Context, workerID string) (float64, error)
}

type DistanceProvider interface {
	GetDistance(ctx context.Context, cityFrom, cityTo string) (float64, error)
}

type MatchingUseCase struct {
	repo     MatchRepository
	analyzer SkillAnalyzer
	searcher WorkerSearcher
	ratings  RatingProvider
	geo      DistanceProvider
}

func NewMatchingUseCase(repo MatchRepository, analyzer SkillAnalyzer, searcher WorkerSearcher, ratings RatingProvider, geo DistanceProvider) *MatchingUseCase {
	return &MatchingUseCase{
		repo:     repo,
		analyzer: analyzer,
		searcher: searcher,
		ratings:  ratings,
		geo:      geo,
	}
}

func (uc *MatchingUseCase) ProcessTaskCreated(taskID, description, city string) {
	ctx := context.Background()

	log.Printf("processing task.created: task_id=%s", taskID)

	matchID, alreadyCompleted := uc.repo.CreatePendingIfAbsent(taskID)
	if alreadyCompleted {
		log.Printf("task %s already matched (match_id=%s), skipping", taskID, matchID)
		return
	}

	analysis, err := uc.analyzer.AnalyzeText(ctx, description)
	if err != nil {
		log.Printf("failed to analyze text for task %s: %v", taskID, err)
		return
	}
	log.Printf("task %s requirements: %v, level: %s, category: %s, urgent: %v",
		taskID, analysis.Requirements, analysis.Level, analysis.Category, analysis.Urgency)

	workers, err := uc.searcher.SearchBySkills(ctx, analysis.Requirements, searchBySkillsLimit)
	if err != nil {
		log.Printf("failed to search workers for task %s: %v", taskID, err)
		return
	}
	if len(workers) == 0 {
		log.Printf("no workers found for task %s", taskID)
		return
	}
	log.Printf("found %d candidate workers for task %s", len(workers), taskID)

	candidates, err := uc.RankCandidates(workers, city)
	if err != nil {
		log.Printf("failed to rank candidates for task %s: %v", taskID, err)
		return
	}

	if len(candidates) == 0 {
		log.Printf("no rated candidates for task %s", taskID)
		return
	}

	best := candidates[0]
	log.Printf("best match for task %s: worker %s (%s) with rating %.2f", taskID, best.WorkerID, best.Name, best.Score)

	matchCandidates := make([]domain.MatchCandidate, len(candidates))
	for i, c := range candidates {
		matchCandidates[i] = domain.MatchCandidate{
			WorkerID:   c.WorkerID,
			Name:       c.Name,
			Score:      c.Score,
			DistanceKm: c.DistanceKm,
		}
	}

	payload, err := json.Marshal(struct {
		TaskID     string `json:"task_id"`
		WorkerID   string `json:"worker_id"`
		WorkerName string `json:"worker_name"`
		MatchID    string `json:"match_id"`
	}{
		TaskID:     taskID,
		WorkerID:   best.WorkerID,
		WorkerName: best.Name,
		MatchID:    matchID,
	})
	if err != nil {
		log.Printf("failed to marshal match.found: %v", err)
		return
	}

	if !uc.repo.CompleteWithEvent(matchID, matchCandidates, payload, natsSubjectMatchFound) {
		log.Printf("task %s: match %s already completed by another handler, skipping", taskID, matchID)
		return
	}
	log.Printf("completed match %s for task %s", matchID, taskID)
}

func (uc *MatchingUseCase) RankCandidates(workers []domain.WorkerInfo, taskCity string) ([]domain.MatchCandidate, error) {
	ctx := context.Background()
	type candidateWithRating struct {
		workerID   string
		name       string
		rating     float64
		distanceKm float64
	}
	var candidates []candidateWithRating
	for _, w := range workers {
		rating, err := uc.ratings.GetAverageRating(ctx, w.ID)
		if err != nil {
			log.Printf("failed to get rating for worker %s: %v", w.ID, err)
			continue
		}
		candidates = append(candidates, candidateWithRating{
			workerID: w.ID,
			name:     w.Name,
			rating:   rating,
		})
	}

	if len(candidates) == 0 {
		return nil, nil
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].rating == candidates[j].rating {
			d1, err1 := uc.geo.GetDistance(ctx, taskCity, "Moscow")
			d2, err2 := uc.geo.GetDistance(ctx, taskCity, "Moscow")
			if err1 == nil && err2 == nil {
				candidates[i].distanceKm = d1
				candidates[j].distanceKm = d2
				return d1 < d2
			}
			return candidates[i].workerID < candidates[j].workerID
		}
		return candidates[i].rating > candidates[j].rating
	})

	result := make([]domain.MatchCandidate, len(candidates))
	for i, c := range candidates {
		result[i] = domain.MatchCandidate{
			WorkerID:   c.workerID,
			Name:       c.name,
			Score:      c.rating,
			DistanceKm: c.distanceKm,
		}
	}
	return result, nil
}

func (uc *MatchingUseCase) ProcessTaskReassignment(taskID, description, city string) {
	uc.ProcessTaskCreated(taskID, description, city)
}

func (uc *MatchingUseCase) FindMatch(taskID, description, city string) string {
	matchID, alreadyCompleted := uc.repo.CreatePendingIfAbsent(taskID)
	if !alreadyCompleted {
		uc.ProcessTaskCreated(taskID, description, city)
	}
	return matchID
}

func (uc *MatchingUseCase) GetMatchResult(matchID string) (*domain.MatchResult, error) {
	return uc.repo.GetByID(matchID)
}
