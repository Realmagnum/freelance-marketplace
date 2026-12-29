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
	searchBySkillsLimit   = 10
	natsSubjectMatchFound = "match.found"
	natsSubjectRejected   = "offer.rejected"

	ratingEpsilon      = 1e-9
	failureReasonLimit = "max reassignments reached"
	failureReasonEmpty = "no candidates remaining"
)

type MatchRepository interface {
	CreatePendingIfAbsent(taskID string) (matchID string, alreadyCompleted bool)
	CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, currentWorkerID, offerID string, payload []byte, subject string) bool
	UpdateResult(matchID string, mutate func(*domain.MatchResult) error, subject string, payload []byte) error
	GetByID(id string) (*domain.MatchResult, error)
	GetByTaskID(taskID string) (*domain.MatchResult, error)
	EnqueueEvent(subject string, payload []byte) error
	IsEventProcessed(eventID string) bool
	MarkEventProcessed(eventID string)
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
	ResolveCity(ctx context.Context, name string) (string, error)
	GetDistancesBatch(ctx context.Context, pairs []domain.CityPair) ([]float64, error)
}

type TaskLifecycle interface {
	AssignWorker(ctx context.Context, taskID, workerID string) error
	ReassignTask(ctx context.Context, taskID, workerID string) error
	FailTask(ctx context.Context, taskID, reason string) error
}

type MatchingUseCase struct {
	repo     MatchRepository
	analyzer SkillAnalyzer
	searcher WorkerSearcher
	ratings  RatingProvider
	geo      GeoProvider
	tasks    TaskLifecycle
	mu       sync.Mutex
}

func NewMatchingUseCase(repo MatchRepository, analyzer SkillAnalyzer, searcher WorkerSearcher, ratings RatingProvider, geo GeoProvider, tasks TaskLifecycle) *MatchingUseCase {
	return &MatchingUseCase{
		repo:     repo,
		analyzer: analyzer,
		searcher: searcher,
		ratings:  ratings,
		geo:      geo,
		tasks:    tasks,
	}
}

func (uc *MatchingUseCase) ProcessTaskCreated(taskID, description, city string) {
	uc.mu.Lock()
	defer uc.mu.Unlock()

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

	candidates := make([]domain.MatchCandidate, 0, len(workers))
	for _, w := range workers {
		rating, err := uc.ratings.GetAverageRating(ctx, w.ID)
		if err != nil {
			log.Printf("failed to get rating for worker %s: %v", w.ID, err)
			continue
		}
		candidates = append(candidates, domain.MatchCandidate{
			WorkerID:   w.ID,
			Name:       w.Name,
			Score:      rating,
			CityID:     w.CityID,
			DistanceKm: math.Inf(1),
		})
	}

	if len(candidates) == 0 {
		log.Printf("no rated candidates for task %s", taskID)
		return
	}

	uc.populateDistances(ctx, taskID, city, candidates)
	sort.Slice(candidates, func(i, j int) bool {
		return lessCandidate(candidates[i], candidates[j])
	})

	best := candidates[0]
	log.Printf("best match for task %s: worker %s (%s) with rating %.2f distance %.2fkm",
		taskID, best.WorkerID, best.Name, best.Score, best.DistanceKm)

	if uc.tasks != nil {
		if err := uc.tasks.AssignWorker(ctx, taskID, best.WorkerID); err != nil {
			log.Printf("warning: failed to assign worker %s to task %s: %v", best.WorkerID, taskID, err)
		}
	}

	offerID := offerIDFor(taskID, best.WorkerID, 0)
	payload, err := buildMatchFoundPayload(taskID, best.WorkerID, best.Name, matchID, offerID, false, 0)
	if err != nil {
		log.Printf("failed to marshal match.found: %v", err)
		return
	}

	if !uc.repo.CompleteWithEvent(matchID, candidates, best.WorkerID, offerID, payload, natsSubjectMatchFound) {
		log.Printf("task %s: match %s already completed by another handler, skipping", taskID, matchID)
		return
	}
	log.Printf("completed match %s for task %s", matchID, taskID)
}

func (uc *MatchingUseCase) populateDistances(ctx context.Context, taskID, city string, candidates []domain.MatchCandidate) {
	if uc.geo == nil || len(candidates) == 0 {
		return
	}
	taskCityID, err := uc.geo.ResolveCity(ctx, city)
	if err != nil || taskCityID == "" {
		log.Printf("task %s: unresolved city %q, treating distances as unknown: %v", taskID, city, err)
		return
	}

	pairs := make([]domain.CityPair, 0, len(candidates))
	indexes := make([]int, 0, len(candidates))
	for i := range candidates {
		if candidates[i].CityID == "" {
			continue
		}
		pairs = append(pairs, domain.CityPair{FromID: candidates[i].CityID, ToID: taskCityID})
		indexes = append(indexes, i)
	}
	if len(pairs) == 0 {
		return
	}

	distances, err := uc.geo.GetDistancesBatch(ctx, pairs)
	if err != nil {
		log.Printf("task %s: failed to get distances batch, treating distances as unknown: %v", taskID, err)
		return
	}
	for i, idx := range indexes {
		if i >= len(distances) {
			break
		}
		d := distances[i]
		if math.IsNaN(d) || d < 0 {
			continue
		}
		candidates[idx].DistanceKm = d
	}
}

func lessCandidate(a, b domain.MatchCandidate) bool {
	if math.Abs(a.Score-b.Score) > ratingEpsilon {
		return a.Score > b.Score
	}
	if a.DistanceKm != b.DistanceKm {
		return a.DistanceKm < b.DistanceKm
	}
	return a.WorkerID < b.WorkerID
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

func (uc *MatchingUseCase) RejectOffer(taskID, workerID, reason string) (string, error) {
	if taskID == "" || workerID == "" {
		return "", fmt.Errorf("task_id and worker_id are required")
	}
	eventID := fmt.Sprintf("%s:%s:%s", natsSubjectRejected, taskID, workerID)
	payload, err := json.Marshal(struct {
		EventID  string `json:"event_id"`
		TaskID   string `json:"task_id"`
		WorkerID string `json:"worker_id"`
		Reason   string `json:"reason"`
	}{
		EventID:  eventID,
		TaskID:   taskID,
		WorkerID: workerID,
		Reason:   reason,
	})
	if err != nil {
		return "", err
	}
	if err := uc.repo.EnqueueEvent(natsSubjectRejected, payload); err != nil {
		return "", err
	}
	log.Printf("offer rejection accepted: task=%s worker=%s event_id=%s", taskID, workerID, eventID)
	return eventID, nil
}

func (uc *MatchingUseCase) HandleOfferRejected(event domain.OfferRejectedEvent) {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	ctx := context.Background()
	if event.TaskID == "" || event.WorkerID == "" {
		log.Printf("ignoring offer.rejected with empty task_id or worker_id")
		return
	}
	eventID := event.EventID
	if eventID == "" {
		eventID = fmt.Sprintf("%s:%s:%s", natsSubjectRejected, event.TaskID, event.WorkerID)
	}
	if uc.repo.IsEventProcessed(eventID) {
		log.Printf("duplicate offer.rejected event %s, skipping", eventID)
		return
	}

	result, err := uc.repo.GetByTaskID(event.TaskID)
	if err != nil {
		log.Printf("offer.rejected for unknown task %s: %v", event.TaskID, err)
		uc.repo.MarkEventProcessed(eventID)
		return
	}
	if result.IsTerminal() {
		log.Printf("offer.rejected for terminal task %s (status=%s), ignoring", event.TaskID, result.Status)
		uc.repo.MarkEventProcessed(eventID)
		return
	}
	if result.CurrentWorkerID != event.WorkerID {
		log.Printf("stale offer.rejected for task %s: worker %s is not current worker %s",
			event.TaskID, event.WorkerID, result.CurrentWorkerID)
		uc.repo.MarkEventProcessed(eventID)
		return
	}

	next := result.NextCandidate()
	if result.ReassignmentCount >= domain.MaxReassignments || next == nil {
		reason := failureReasonEmpty
		if result.ReassignmentCount >= domain.MaxReassignments {
			reason = failureReasonLimit
		}
		if uc.tasks != nil {
			if err := uc.tasks.FailTask(ctx, event.TaskID, reason); err != nil {
				log.Printf("failed to mark task %s as failed: %v", event.TaskID, err)
				return
			}
		}
		if err := uc.repo.UpdateResult(result.MatchID, func(m *domain.MatchResult) error {
			m.MarkFailed()
			return nil
		}, "", nil); err != nil {
			log.Printf("failed to persist failed match %s: %v", result.MatchID, err)
			return
		}
		uc.repo.MarkEventProcessed(eventID)
		log.Printf("task %s failed after rejection by worker %s: %s", event.TaskID, event.WorkerID, reason)
		return
	}

	nextCandidate := *next
	if uc.tasks != nil {
		if err := uc.tasks.ReassignTask(ctx, event.TaskID, nextCandidate.WorkerID); err != nil {
			log.Printf("failed to reassign task %s to worker %s: %v", event.TaskID, nextCandidate.WorkerID, err)
			return
		}
	}

	newCount := result.ReassignmentCount + 1
	newOfferID := offerIDFor(event.TaskID, nextCandidate.WorkerID, newCount)
	payload, err := buildMatchFoundPayload(event.TaskID, nextCandidate.WorkerID, nextCandidate.Name, result.MatchID, newOfferID, true, newCount)
	if err != nil {
		log.Printf("failed to marshal reassignment match.found: %v", err)
		return
	}

	if err := uc.repo.UpdateResult(result.MatchID, func(m *domain.MatchResult) error {
		m.ApplyReassignment(nextCandidate, newOfferID)
		return nil
	}, natsSubjectMatchFound, payload); err != nil {
		log.Printf("failed to persist reassignment for match %s: %v", result.MatchID, err)
		return
	}
	uc.repo.MarkEventProcessed(eventID)
	log.Printf("reassigned task %s from worker %s to worker %s (reassignment #%d, offer %s)",
		event.TaskID, event.WorkerID, nextCandidate.WorkerID, newCount, newOfferID)
}

func offerIDFor(taskID, workerID string, reassignmentCount int32) string {
	return fmt.Sprintf("%s:%s:%d", taskID, workerID, reassignmentCount)
}

func buildMatchFoundPayload(taskID, workerID, workerName, matchID, offerID string, isReassignment bool, reassignmentCount int32) ([]byte, error) {
	return json.Marshal(struct {
		TaskID            string `json:"task_id"`
		WorkerID          string `json:"worker_id"`
		WorkerName        string `json:"worker_name"`
		MatchID           string `json:"match_id"`
		OfferID           string `json:"offer_id"`
		IsReassignment    bool   `json:"is_reassignment"`
		ReassignmentCount int32  `json:"reassignment_count"`
	}{
		TaskID:            taskID,
		WorkerID:          workerID,
		WorkerName:        workerName,
		MatchID:           matchID,
		OfferID:           offerID,
		IsReassignment:    isReassignment,
		ReassignmentCount: reassignmentCount,
	})
}
