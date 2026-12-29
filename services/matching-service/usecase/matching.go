package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

const (
	searchBySkillsLimit       = 10
	natsSubjectMatchFound     = "match.found"
	natsSubjectMatchingFailed = "matching.failed"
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

type GeoProvider interface {
	GetDistancesBatch(ctx context.Context, fromCity string, toCities []string) ([]float64, error)
}

type MatchingUseCase struct {
	repo     MatchRepository
	analyzer SkillAnalyzer
	searcher WorkerSearcher
	ratings  RatingProvider
	geo      GeoProvider

	mu              sync.Mutex
	seenDedup       map[string]bool
	cachedSkills    map[string][]string
}

func NewMatchingUseCase(repo MatchRepository, analyzer SkillAnalyzer, searcher WorkerSearcher, ratings RatingProvider) *MatchingUseCase {
	return &MatchingUseCase{
		repo:         repo,
		analyzer:     analyzer,
		searcher:     searcher,
		ratings:      ratings,
		seenDedup:    make(map[string]bool),
		cachedSkills: make(map[string][]string),
	}
}

func (uc *MatchingUseCase) SetGeoProvider(geo GeoProvider) {
	uc.geo = geo
}

func (uc *MatchingUseCase) ProcessTaskCreated(taskID, description, city string) {
	ctx := context.Background()

	log.Printf("processing task.created: task_id=%s", taskID)

	matchID, alreadyCompleted := uc.repo.CreatePendingIfAbsent(taskID)
	if alreadyCompleted {
		log.Printf("task %s already matched (match_id=%s), skipping", taskID, matchID)
		return
	}

	uc.runMatching(ctx, matchID, taskID, description, city, 0, nil)
}

func (uc *MatchingUseCase) ProcessOfferRejected(taskID, description, city string, reassignmentCount int32, rejectedWorkerIDs []string) {
	ctx := context.Background()
	dedupKey := fmt.Sprintf("reassignment:%s:%d", taskID, reassignmentCount)

	uc.mu.Lock()
	if uc.seenDedup[dedupKey] {
		uc.mu.Unlock()
		log.Printf("duplicate offer.rejected %s, skipping", dedupKey)
		return
	}
	uc.seenDedup[dedupKey] = true
	uc.mu.Unlock()

	matchID, _ := uc.repo.CreatePendingIfAbsent(fmt.Sprintf("%s-r%d", taskID, reassignmentCount))
	uc.runMatching(ctx, matchID, taskID, description, city, reassignmentCount, rejectedWorkerIDs)
}

func (uc *MatchingUseCase) runMatching(ctx context.Context, matchID, taskID, description, city string, reassignmentCount int32, rejectedWorkerIDs []string) {
	uc.mu.Lock()
	requirements, cached := uc.cachedSkills[taskID]
	uc.mu.Unlock()

	if !cached {
		analysis, err := uc.analyzer.AnalyzeText(ctx, description)
		if err != nil {
			log.Printf("failed to analyze text for task %s: %v", taskID, err)
			return
		}
		requirements = analysis.Requirements
		uc.mu.Lock()
		uc.cachedSkills[taskID] = requirements
		uc.mu.Unlock()
	}

	workers, err := uc.searcher.SearchBySkills(ctx, requirements, searchBySkillsLimit)
	if err != nil {
		log.Printf("failed to search workers for task %s: %v", taskID, err)
		return
	}

	rejectedSet := make(map[string]bool, len(rejectedWorkerIDs))
	for _, id := range rejectedWorkerIDs {
		rejectedSet[id] = true
	}

	var eligible []domain.WorkerInfo
	for _, w := range workers {
		if !rejectedSet[w.ID] {
			eligible = append(eligible, w)
		}
	}

	if len(eligible) == 0 {
		log.Printf("no eligible workers found for task %s", taskID)
		failPayload, _ := json.Marshal(struct {
			TaskID            string `json:"task_id"`
			ReassignmentCount int32  `json:"reassignment_count"`
			Reason            string `json:"reason"`
		}{
			TaskID:            taskID,
			ReassignmentCount: reassignmentCount,
			Reason:            "no eligible candidates",
		})
		uc.repo.CompleteWithEvent(matchID, nil, failPayload, natsSubjectMatchingFailed)
		return
	}

	var distances []float64
	if uc.geo != nil && city != "" {
		toCities := make([]string, len(eligible))
		for i, w := range eligible {
			toCities[i] = w.City
		}
		d, err := uc.geo.GetDistancesBatch(ctx, city, toCities)
		if err != nil {
			log.Printf("WARNING: geo GetDistancesBatch failed for task %s: %v (using fallback)", taskID, err)
		} else if len(d) == len(eligible) {
			distances = d
		}
	}

	type candidateWithRating struct {
		workerID string
		name     string
		rating   float64
		distance float64
	}
	var candidates []candidateWithRating
	for i, w := range eligible {
		rating, err := uc.ratings.GetAverageRating(ctx, w.ID)
		if err != nil {
			log.Printf("failed to get rating for worker %s: %v", w.ID, err)
			continue
		}
		dist := math.MaxFloat64
		if distances != nil {
			dist = distances[i]
		}
		candidates = append(candidates, candidateWithRating{
			workerID: w.ID,
			name:     w.Name,
			rating:   rating,
			distance: dist,
		})
	}

	if len(candidates) == 0 {
		log.Printf("no rated candidates for task %s", taskID)
		return
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].rating != candidates[j].rating {
			return candidates[i].rating > candidates[j].rating
		}
		return candidates[i].distance < candidates[j].distance
	})

	best := candidates[0]
	log.Printf("best match for task %s: worker %s (%s) with rating %.2f", taskID, best.workerID, best.name, best.rating)

	matchCandidates := make([]domain.MatchCandidate, len(candidates))
	for i, c := range candidates {
		matchCandidates[i] = domain.MatchCandidate{
			WorkerID: c.workerID,
			Name:     c.name,
			Score:    c.rating,
		}
	}

	payload, err := json.Marshal(struct {
		TaskID     string `json:"task_id"`
		WorkerID   string `json:"worker_id"`
		WorkerName string `json:"worker_name"`
		MatchID    string `json:"match_id"`
	}{
		TaskID:     taskID,
		WorkerID:   best.workerID,
		WorkerName: best.name,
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
