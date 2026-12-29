package repository

import (
	"fmt"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

type MemoryMatchRepository struct {
	mu            sync.Mutex
	results       map[string]*domain.MatchResult
	analysisCache map[string]domain.AnalysisResult
	distanceCache map[domain.CityPair]domain.DistanceResult
	outbox        []*domain.OutboxEvent
	seq           int
	evtSeq        int
}

func NewMemoryMatchRepository() *MemoryMatchRepository {
	return &MemoryMatchRepository{
		results:       make(map[string]*domain.MatchResult),
		analysisCache: make(map[string]domain.AnalysisResult),
		distanceCache: make(map[domain.CityPair]domain.DistanceResult),
	}
}

func (r *MemoryMatchRepository) nextID() string {
	r.seq++
	return fmt.Sprintf("match-%d", r.seq)
}

func (r *MemoryMatchRepository) nextEventID() string {
	r.evtSeq++
	return fmt.Sprintf("mevt-%d", r.evtSeq)
}

func (r *MemoryMatchRepository) CreatePendingIfAbsent(taskID string) (matchID string, alreadyCompleted bool) {
	return r.CreatePendingAttemptIfAbsent(taskID, 0)
}

func (r *MemoryMatchRepository) CreatePendingAttemptIfAbsent(taskID string, attempt int32) (matchID string, alreadyFinalized bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, result := range r.results {
		if result.TaskID == taskID && result.Attempt == attempt {
			return result.MatchID, result.IsTerminal()
		}
	}

	matchID = r.nextID()
	r.results[matchID] = &domain.MatchResult{
		MatchID: matchID,
		TaskID:  taskID,
		Attempt: attempt,
		Status:  domain.MatchStatusPending,
	}
	return matchID, false
}

func (r *MemoryMatchRepository) CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, payload []byte, subject string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.results[matchID]
	if !ok || existing.IsTerminal() {
		return false
	}

	existing.Candidates = append([]domain.MatchCandidate(nil), candidates...)
	existing.Status = domain.MatchStatusCompleted

	evtID := r.nextEventID()
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      evtID,
		Subject: subject,
		Payload: payload,
	})
	return true
}

func (r *MemoryMatchRepository) FailWithEvent(matchID string, payload []byte, subject string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.results[matchID]
	if !ok || existing.IsTerminal() {
		return false
	}

	existing.Status = domain.MatchStatusFailed

	evtID := r.nextEventID()
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      evtID,
		Subject: subject,
		Payload: payload,
	})
	return true
}

func (r *MemoryMatchRepository) GetCachedAnalysis(taskID string) (domain.AnalysisResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	cached, ok := r.analysisCache[taskID]
	if !ok {
		return domain.AnalysisResult{}, false
	}
	cached.Requirements = append([]string(nil), cached.Requirements...)
	return cached, true
}

func (r *MemoryMatchRepository) SaveCachedAnalysis(taskID string, analysis domain.AnalysisResult) {
	r.mu.Lock()
	defer r.mu.Unlock()

	copied := analysis
	copied.Requirements = append([]string(nil), analysis.Requirements...)
	r.analysisCache[taskID] = copied
}

func (r *MemoryMatchRepository) GetCachedDistance(pair domain.CityPair) (domain.DistanceResult, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	res, ok := r.distanceCache[pair]
	return res, ok
}

func (r *MemoryMatchRepository) SaveCachedDistance(pair domain.CityPair, result domain.DistanceResult) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.distanceCache[pair] = result
}

func (r *MemoryMatchRepository) GetByID(id string) (*domain.MatchResult, error) {
	r.mu.Lock()
	result, ok := r.results[id]
	if !ok {
		r.mu.Unlock()
		return nil, domain.NewMatchNotFound(id)
	}
	copied := *result
	copied.Candidates = append([]domain.MatchCandidate(nil), result.Candidates...)
	r.mu.Unlock()
	return &copied, nil
}

func (r *MemoryMatchRepository) PollEvents() []domain.OutboxEvent {
	r.mu.Lock()
	defer r.mu.Unlock()

	var result []domain.OutboxEvent
	for _, e := range r.outbox {
		if !e.Published {
			result = append(result, *e)
		}
	}
	return result
}

func (r *MemoryMatchRepository) MarkPublished(eventID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, e := range r.outbox {
		if e.ID == eventID {
			e.Published = true
			return
		}
	}
}
