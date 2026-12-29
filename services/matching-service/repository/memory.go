package repository

import (
	"fmt"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
)

type MemoryMatchRepository struct {
	mu        sync.Mutex
	results   map[string]*domain.MatchResult
	outbox    []*domain.OutboxEvent
	processed map[string]bool
	seq       int
	evtSeq    int
}

func NewMemoryMatchRepository() *MemoryMatchRepository {
	return &MemoryMatchRepository{
		results:   make(map[string]*domain.MatchResult),
		processed: make(map[string]bool),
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
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, result := range r.results {
		if result.TaskID == taskID {
			return result.MatchID, result.Status != domain.MatchStatusPending
		}
	}

	matchID = r.nextID()
	r.results[matchID] = &domain.MatchResult{
		MatchID:         matchID,
		TaskID:          taskID,
		RejectedWorkers: make(map[string]bool),
		Status:          domain.MatchStatusPending,
	}
	return matchID, false
}

func (r *MemoryMatchRepository) CompleteWithEvent(matchID string, candidates []domain.MatchCandidate, currentWorkerID, offerID string, payload []byte, subject string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.results[matchID]
	if !ok {
		return false
	}
	if existing.Status != domain.MatchStatusPending {
		return false
	}

	existing.Candidates = append([]domain.MatchCandidate(nil), candidates...)
	existing.RejectedWorkers = make(map[string]bool)
	existing.CurrentWorkerID = currentWorkerID
	existing.CurrentOfferID = offerID
	existing.Status = domain.MatchStatusCompleted

	evtID := r.nextEventID()
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      evtID,
		Subject: subject,
		Payload: payload,
	})
	return true
}

func (r *MemoryMatchRepository) UpdateResult(matchID string, mutate func(*domain.MatchResult) error, subject string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	result, ok := r.results[matchID]
	if !ok {
		return domain.NewMatchNotFound(matchID)
	}
	if err := mutate(result); err != nil {
		return err
	}
	if subject != "" {
		r.outbox = append(r.outbox, &domain.OutboxEvent{
			ID:      r.nextEventID(),
			Subject: subject,
			Payload: payload,
		})
	}
	return nil
}

func (r *MemoryMatchRepository) GetByID(id string) (*domain.MatchResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result, ok := r.results[id]
	if !ok {
		return nil, domain.NewMatchNotFound(id)
	}
	return copyResult(result), nil
}

func (r *MemoryMatchRepository) GetByTaskID(taskID string) (*domain.MatchResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, result := range r.results {
		if result.TaskID == taskID {
			return copyResult(result), nil
		}
	}
	return nil, &domain.ErrNotFound{Entity: "match for task", ID: taskID}
}

func (r *MemoryMatchRepository) EnqueueEvent(subject string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      r.nextEventID(),
		Subject: subject,
		Payload: payload,
	})
	return nil
}

func (r *MemoryMatchRepository) IsEventProcessed(eventID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.processed[eventID]
}

func (r *MemoryMatchRepository) MarkEventProcessed(eventID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.processed[eventID] = true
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

func copyResult(result *domain.MatchResult) *domain.MatchResult {
	copy := *result
	copy.Candidates = append([]domain.MatchCandidate(nil), result.Candidates...)
	copy.RejectedWorkers = make(map[string]bool, len(result.RejectedWorkers))
	for k, v := range result.RejectedWorkers {
		copy.RejectedWorkers[k] = v
	}
	return &copy
}
