package usecase

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"sort"
	"strings"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

const (
	searchBySkillsLimit    = 10
	excludedSearchPadding  = 3
	ratingTieEpsilon       = 1e-9
	NATSSubjectMatchFound  = "match.found"
	NATSSubjectMatchFailed = "match.failed"
)

type MatchRepository interface {
	CreatePendingIfAbsent(taskID string) (matchID string, alreadyCompleted bool)
	CreatePendingAttemptIfAbsent(taskID string, attempt int32) (matchID string, alreadyFinalized bool)
	CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, payload []byte, subject string) bool
	FailWithEvent(matchID string, payload []byte, subject string) bool
	GetCachedAnalysis(taskID string) (domain.AnalysisResult, bool)
	SaveCachedAnalysis(taskID string, analysis domain.AnalysisResult)
	GetCachedDistance(pair domain.CityPair) (domain.DistanceResult, bool)
	SaveCachedDistance(pair domain.CityPair, result domain.DistanceResult)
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
	GetDistancesBatch(ctx context.Context, pairs []domain.CityPair) ([]domain.DistanceResult, error)
}

type MatchingUseCase struct {
	repo     MatchRepository
	analyzer SkillAnalyzer
	searcher WorkerSearcher
	ratings  RatingProvider
	geo      DistanceProvider
}

func NewMatchingUseCase(
	repo MatchRepository,
	analyzer SkillAnalyzer,
	searcher WorkerSearcher,
	ratings RatingProvider,
	geo DistanceProvider,
) *MatchingUseCase {
	return &MatchingUseCase{
		repo:     repo,
		analyzer: analyzer,
		searcher: searcher,
		ratings:  ratings,
		geo:      geo,
	}
}

type matchRequest struct {
	TaskID            string
	ClientID          string
	Description       string
	City              string
	Attempt           int32
	ExcludedWorkerIDs []string
	PreviousWorkerID  string
	IsReassignment    bool
}

type scoredCandidate struct {
	workerID      string
	name          string
	cityID        string
	cityName      string
	rating        float64
	distanceKm    float64
	distanceKnown bool
}

func (uc *MatchingUseCase) ProcessTaskCreated(event domain.TaskCreatedEvent) {
	uc.processMatch(context.Background(), matchRequest{
		TaskID:         event.TaskID,
		ClientID:       event.ClientID,
		Description:    event.Description,
		City:           event.City,
		Attempt:        0,
		IsReassignment: false,
	})
}

func (uc *MatchingUseCase) ProcessOfferRejected(event domain.OfferRejectedEvent) {
	excluded := append([]string(nil), event.RejectedWorkerIDs...)
	if event.RejectedWorkerID != "" {
		excluded = append(excluded, event.RejectedWorkerID)
	}
	uc.processMatch(context.Background(), matchRequest{
		TaskID:            event.TaskID,
		ClientID:          event.ClientID,
		Description:       event.Description,
		City:              event.City,
		Attempt:           event.ReassignmentCount,
		ExcludedWorkerIDs: excluded,
		PreviousWorkerID:  event.RejectedWorkerID,
		IsReassignment:    true,
	})
}

func (uc *MatchingUseCase) processMatch(ctx context.Context, req matchRequest) string {
	log.Printf("processing match: task_id=%s attempt=%d is_reassignment=%v excluded=%v",
		req.TaskID, req.Attempt, req.IsReassignment, req.ExcludedWorkerIDs)

	matchID, alreadyFinalized := uc.repo.CreatePendingAttemptIfAbsent(req.TaskID, req.Attempt)
	if alreadyFinalized {
		log.Printf("task %s attempt %d already finalized (match_id=%s), skipping", req.TaskID, req.Attempt, matchID)
		return matchID
	}

	if req.Attempt > domain.MaxReassignments {
		log.Printf("task %s attempt %d exceeds max reassignments (%d), emitting match.failed",
			req.TaskID, req.Attempt, domain.MaxReassignments)
		uc.emitMatchFailed(matchID, req, domain.FailureReasonMaxReassignments)
		return matchID
	}

	analysis, ok := uc.repo.GetCachedAnalysis(req.TaskID)
	if !ok {
		var err error
		analysis, err = uc.analyzer.AnalyzeText(ctx, req.Description)
		if err != nil {
			log.Printf("transient failure analyzing text for task %s attempt %d: %v (attempt remains pending)",
				req.TaskID, req.Attempt, err)
			return matchID
		}
		uc.repo.SaveCachedAnalysis(req.TaskID, analysis)
	}

	if !analysis.HasRequirements() {
		log.Printf("no skill requirements extracted for task %s attempt %d", req.TaskID, req.Attempt)
		uc.emitMatchFailed(matchID, req, domain.FailureReasonNoEligibleCandidates)
		return matchID
	}

	limit := searchBySkillsLimit + len(req.ExcludedWorkerIDs)*excludedSearchPadding
	workers, err := uc.searcher.SearchBySkills(ctx, analysis.Requirements, limit)
	if err != nil {
		log.Printf("transient failure searching workers for task %s attempt %d: %v (attempt remains pending)",
			req.TaskID, req.Attempt, err)
		return matchID
	}

	excludedSet := make(map[string]struct{}, len(req.ExcludedWorkerIDs))
	for _, id := range req.ExcludedWorkerIDs {
		if id != "" {
			excludedSet[id] = struct{}{}
		}
	}

	eligibleWorkers := make([]domain.WorkerInfo, 0, len(workers))
	for _, w := range workers {
		if _, isExcluded := excludedSet[w.ID]; isExcluded {
			continue
		}
		eligibleWorkers = append(eligibleWorkers, w)
	}

	if len(eligibleWorkers) == 0 {
		log.Printf("no eligible workers remaining for task %s attempt %d", req.TaskID, req.Attempt)
		uc.emitMatchFailed(matchID, req, domain.FailureReasonNoEligibleCandidates)
		return matchID
	}

	candidates := make([]scoredCandidate, 0, len(eligibleWorkers))
	ratingErrors := 0
	for _, w := range eligibleWorkers {
		rating, err := uc.ratings.GetAverageRating(ctx, w.ID)
		if err != nil {
			ratingErrors++
			log.Printf("failed to get rating for worker %s: %v", w.ID, err)
			continue
		}
		candidates = append(candidates, scoredCandidate{
			workerID: w.ID,
			name:     w.Name,
			cityID:   w.CityID,
			cityName: w.CityName,
			rating:   rating,
		})
	}

	if len(candidates) == 0 {
		if ratingErrors == len(eligibleWorkers) {
			log.Printf("all rating lookups failed transiently for task %s attempt %d (attempt remains pending)",
				req.TaskID, req.Attempt)
			return matchID
		}
		uc.emitMatchFailed(matchID, req, domain.FailureReasonNoEligibleCandidates)
		return matchID
	}

	taskCity := strings.TrimSpace(req.City)
	if taskCity == "" {
		taskCity = strings.TrimSpace(analysis.City)
	}
	uc.resolveTiedDistances(ctx, taskCity, candidates)

	sort.Slice(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].rating-candidates[j].rating) > ratingTieEpsilon {
			return candidates[i].rating > candidates[j].rating
		}
		if candidates[i].distanceKnown != candidates[j].distanceKnown {
			return candidates[i].distanceKnown
		}
		if candidates[i].distanceKnown && candidates[j].distanceKnown {
			if math.Abs(candidates[i].distanceKm-candidates[j].distanceKm) > ratingTieEpsilon {
				return candidates[i].distanceKm < candidates[j].distanceKm
			}
		}
		return candidates[i].workerID < candidates[j].workerID
	})

	best := candidates[0]
	log.Printf("best match for task %s (attempt %d): worker %s (%s) rating=%.2f dist_known=%v dist_km=%.2f",
		req.TaskID, req.Attempt, best.workerID, best.name, best.rating, best.distanceKnown, best.distanceKm)

	matchCandidates := make([]domain.MatchCandidate, len(candidates))
	for i, c := range candidates {
		matchCandidates[i] = domain.MatchCandidate{
			WorkerID:      c.workerID,
			Name:          c.name,
			Score:         c.rating,
			DistanceKm:    c.distanceKm,
			DistanceKnown: c.distanceKnown,
		}
	}

	payload, err := json.Marshal(struct {
		MatchID          string `json:"match_id"`
		TaskID           string `json:"task_id"`
		ClientID         string `json:"client_id"`
		WorkerID         string `json:"worker_id"`
		WorkerName       string `json:"worker_name"`
		Attempt          int32  `json:"attempt"`
		IsReassignment   bool   `json:"is_reassignment"`
		PreviousWorkerID string `json:"previous_worker_id,omitempty"`
	}{
		MatchID:          matchID,
		TaskID:           req.TaskID,
		ClientID:         req.ClientID,
		WorkerID:         best.workerID,
		WorkerName:       best.name,
		Attempt:          req.Attempt,
		IsReassignment:   req.IsReassignment,
		PreviousWorkerID: req.PreviousWorkerID,
	})
	if err != nil {
		log.Printf("failed to marshal match.found: %v", err)
		return matchID
	}

	if !uc.repo.CompleteWithEvent(matchID, matchCandidates, payload, NATSSubjectMatchFound) {
		log.Printf("task %s: match %s already finalized by another handler, skipping", req.TaskID, matchID)
		return matchID
	}
	log.Printf("completed match %s for task %s (attempt=%d)", matchID, req.TaskID, req.Attempt)
	return matchID
}

func (uc *MatchingUseCase) resolveTiedDistances(ctx context.Context, taskCity string, candidates []scoredCandidate) {
	if uc.geo == nil || taskCity == "" || len(candidates) < 2 {
		return
	}

	isTied := make([]bool, len(candidates))
	hasTie := false
	for i := 0; i < len(candidates); i++ {
		for j := i + 1; j < len(candidates); j++ {
			if math.Abs(candidates[i].rating-candidates[j].rating) <= ratingTieEpsilon {
				isTied[i] = true
				isTied[j] = true
				hasTie = true
			}
		}
	}
	if !hasTie {
		return
	}

	resolvedByCity := make(map[string]domain.DistanceResult)
	pairIdxByCity := make(map[string]int)
	var uncachedPairs []domain.CityPair
	candidateCityKey := make([]string, len(candidates))

	for i, c := range candidates {
		if !isTied[i] {
			continue
		}
		workerCity := strings.TrimSpace(c.cityID)
		if workerCity == "" {
			workerCity = strings.TrimSpace(c.cityName)
		}
		if workerCity == "" {
			continue
		}
		candidateCityKey[i] = workerCity
		if _, alreadyResolved := resolvedByCity[workerCity]; alreadyResolved {
			continue
		}
		pair := domain.CityPair{From: taskCity, To: workerCity}
		if cached, ok := uc.repo.GetCachedDistance(pair); ok {
			resolvedByCity[workerCity] = cached
			continue
		}
		if _, queued := pairIdxByCity[workerCity]; !queued {
			pairIdxByCity[workerCity] = len(uncachedPairs)
			uncachedPairs = append(uncachedPairs, pair)
		}
	}

	if len(uncachedPairs) > 0 {
		results, err := uc.geo.GetDistancesBatch(ctx, uncachedPairs)
		if err != nil {
			log.Printf("geo GetDistancesBatch failed for task city %q: %v (leaving uncached distances unknown, never 0)", taskCity, err)
		} else if len(results) != len(uncachedPairs) {
			log.Printf("geo GetDistancesBatch returned %d results for %d pairs (leaving uncached distances unknown)", len(results), len(uncachedPairs))
		} else {
			for idx, pair := range uncachedPairs {
				res := results[idx]
				resolvedByCity[pair.To] = res
				uc.repo.SaveCachedDistance(pair, res)
			}
		}
	}

	for i := range candidates {
		key := candidateCityKey[i]
		if key == "" {
			continue
		}
		if res, ok := resolvedByCity[key]; ok && res.Known {
			candidates[i].distanceKm = res.Km
			candidates[i].distanceKnown = true
		}
	}
}

func (uc *MatchingUseCase) emitMatchFailed(matchID string, req matchRequest, reason string) {
	payload, err := json.Marshal(struct {
		MatchID  string `json:"match_id"`
		TaskID   string `json:"task_id"`
		ClientID string `json:"client_id"`
		Attempt  int32  `json:"attempt"`
		Reason   string `json:"reason"`
	}{
		MatchID:  matchID,
		TaskID:   req.TaskID,
		ClientID: req.ClientID,
		Attempt:  req.Attempt,
		Reason:   reason,
	})
	if err != nil {
		log.Printf("failed to marshal match.failed: %v", err)
		return
	}
	if !uc.repo.FailWithEvent(matchID, payload, NATSSubjectMatchFailed) {
		log.Printf("task %s: match %s already finalized, skipping match.failed", req.TaskID, matchID)
	}
}

func (uc *MatchingUseCase) FindMatch(taskID, description, city string) string {
	return uc.processMatch(context.Background(), matchRequest{
		TaskID:         taskID,
		Description:    description,
		City:           city,
		Attempt:        0,
		IsReassignment: false,
	})
}

func (uc *MatchingUseCase) GetMatchResult(matchID string) (*domain.MatchResult, error) {
	return uc.repo.GetByID(matchID)
}
