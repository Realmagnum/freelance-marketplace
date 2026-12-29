package repository

import (
	"fmt"
	"sync"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

type MemoryTaskRepository struct {
	mu              sync.Mutex
	tasks           map[string]*domain.Task
	outbox          []*domain.OutboxEvent
	processedEvents map[string]bool
	seq             int
	evtSeq          int
}

func NewMemoryTaskRepository() *MemoryTaskRepository {
	r := &MemoryTaskRepository{
		tasks:           make(map[string]*domain.Task),
		processedEvents: make(map[string]bool),
		seq:             5,
	}
	r.seedTasks()
	return r
}

func (r *MemoryTaskRepository) seedTasks() {
	seeds := []struct {
		id          string
		description string
		clientID    string
		city        string
	}{
		{"task-1", "Fix leaking faucet in the kitchen", "client-1", "moscow"},
		{"task-2", "Install new electrical outlets in the living room", "client-1", "moscow"},
		{"task-3", "Paint walls in 2-bedroom apartment", "client-2", "spb"},
		{"task-4", "Assemble IKEA furniture set", "client-3", "novosibirsk"},
		{"task-5", "Deep cleaning of 3-bedroom house", "client-2", "moscow"},
	}
	for _, seed := range seeds {
		r.tasks[seed.id] = &domain.Task{
			ID:          seed.id,
			Description: seed.description,
			ClientID:    seed.clientID,
			City:        seed.city,
			Status:      domain.TaskStatusOpen,
		}
	}
}

func copyTask(t *domain.Task) domain.Task {
	c := *t
	if len(t.RejectedWorkerIDs) > 0 {
		c.RejectedWorkerIDs = append([]string(nil), t.RejectedWorkerIDs...)
	}
	return c
}

func (r *MemoryTaskRepository) nextEventIDLocked() string {
	r.evtSeq++
	return fmt.Sprintf("evt-%d", r.evtSeq)
}

func (r *MemoryTaskRepository) NextID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	return fmt.Sprintf("task-%d", r.seq)
}

func (r *MemoryTaskRepository) CreateWithEvent(task *domain.Task, subject string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	copied := copyTask(task)
	r.tasks[task.ID] = &copied

	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      r.nextEventIDLocked(),
		Subject: subject,
		Payload: payload,
	})
	return nil
}

func (r *MemoryTaskRepository) GetByID(id string) (*domain.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[id]
	if !ok {
		return nil, &domain.ErrNotFound{TaskID: id}
	}
	copied := copyTask(task)
	return &copied, nil
}

func (r *MemoryTaskRepository) List(clientID string) ([]domain.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var tasks []domain.Task
	for _, t := range r.tasks {
		if clientID == "" || t.ClientID == clientID {
			tasks = append(tasks, copyTask(t))
		}
	}
	return tasks, nil
}

func (r *MemoryTaskRepository) RejectOfferAtomic(
	taskID, workerID string,
	maxReassignments int32,
	buildRejected domain.OutboxEventBuilder,
	buildFailed domain.OutboxEventBuilder,
) (domain.RejectOfferResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	task, ok := r.tasks[taskID]
	if !ok {
		return domain.RejectOfferResult{}, &domain.ErrNotFound{TaskID: taskID}
	}
	if task.Status == domain.TaskStatusFailed {
		return domain.RejectOfferResult{}, &domain.ErrInvalidStatus{From: task.Status, To: domain.TaskStatusOpen}
	}
	if task.Status != domain.TaskStatusAssigned || task.AssignedWorkerID == "" {
		return domain.RejectOfferResult{}, &domain.ErrInvalidStatus{From: task.Status, To: domain.TaskStatusOpen}
	}
	if task.AssignedWorkerID != workerID {
		return domain.RejectOfferResult{}, &domain.ErrWorkerMismatch{
			TaskID:   taskID,
			Expected: task.AssignedWorkerID,
			Actual:   workerID,
		}
	}

	next := copyTask(task)
	if !next.HasRejected(workerID) {
		next.RejectedWorkerIDs = append(next.RejectedWorkerIDs, workerID)
	}
	next.AssignedWorkerID = ""

	evtID := r.nextEventIDLocked()
	var (
		subject   string
		payload   []byte
		err       error
		triggered bool
	)

	if next.ReassignmentCount < maxReassignments {
		next.ReassignmentCount++
		next.Status = domain.TaskStatusOpen
		triggered = true
		subject, payload, err = buildRejected(next, evtID)
	} else {
		next.Status = domain.TaskStatusFailed
		triggered = false
		subject, payload, err = buildFailed(next, evtID)
	}
	if err != nil {
		return domain.RejectOfferResult{}, err
	}

	*task = next
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      evtID,
		Subject: subject,
		Payload: payload,
	})

	return domain.RejectOfferResult{
		TaskID:                task.ID,
		Status:                task.Status,
		ReassignmentCount:     task.ReassignmentCount,
		ReassignmentTriggered: triggered,
	}, nil
}

func (r *MemoryTaskRepository) ApplyMatchFound(dedupKey string, event domain.MatchFoundEvent) (bool, string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.processedEvents[dedupKey] {
		return false, "duplicate"
	}

	task, ok := r.tasks[event.TaskID]
	if !ok {
		return false, "task_not_found"
	}
	if task.Status == domain.TaskStatusFailed {
		r.processedEvents[dedupKey] = true
		return false, "terminal_failed"
	}
	if event.Attempt != task.ReassignmentCount {
		r.processedEvents[dedupKey] = true
		return false, "stale_attempt"
	}
	if task.Status != domain.TaskStatusOpen {
		r.processedEvents[dedupKey] = true
		return false, "not_open"
	}
	if task.HasRejected(event.WorkerID) {
		r.processedEvents[dedupKey] = true
		return false, "already_rejected_worker"
	}

	task.AssignedWorkerID = event.WorkerID
	task.Status = domain.TaskStatusAssigned
	r.processedEvents[dedupKey] = true
	return true, ""
}

func (r *MemoryTaskRepository) ApplyMatchFailed(
	dedupKey string,
	event domain.MatchFailedEvent,
	buildFailed domain.OutboxEventBuilder,
) (bool, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.processedEvents[dedupKey] {
		return false, "duplicate", nil
	}

	task, ok := r.tasks[event.TaskID]
	if !ok {
		return false, "task_not_found", nil
	}
	if task.Status == domain.TaskStatusFailed {
		r.processedEvents[dedupKey] = true
		return false, "already_failed", nil
	}
	if event.Attempt != task.ReassignmentCount {
		r.processedEvents[dedupKey] = true
		return false, "stale_attempt", nil
	}
	if task.Status != domain.TaskStatusOpen {
		r.processedEvents[dedupKey] = true
		return false, "not_open", nil
	}

	next := copyTask(task)
	next.Status = domain.TaskStatusFailed
	next.AssignedWorkerID = ""

	evtID := r.nextEventIDLocked()
	subject, payload, err := buildFailed(next, evtID)
	if err != nil {
		return false, "marshal_error", err
	}

	*task = next
	r.processedEvents[dedupKey] = true
	r.outbox = append(r.outbox, &domain.OutboxEvent{
		ID:      evtID,
		Subject: subject,
		Payload: payload,
	})
	return true, "", nil
}

func (r *MemoryTaskRepository) PollEvents() []domain.OutboxEvent {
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

func (r *MemoryTaskRepository) MarkPublished(eventID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, e := range r.outbox {
		if e.ID == eventID {
			e.Published = true
			return
		}
	}
}
