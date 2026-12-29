package usecase

import (
	"encoding/json"
	"log"

	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
)

const (
	natsSubjectTaskCreated   = "task.created"
	natsSubjectOfferRejected = "offer.rejected"
	natsSubjectTaskFailed    = "task.failed"
)

type TaskRepository interface {
	NextID() string
	CreateWithEvent(task *domain.Task, subject string, payload []byte) error
	UpdateWithEvent(task *domain.Task, subject string, payload []byte) error
	GetByID(id string) (*domain.Task, error)
	List(clientID string) ([]domain.Task, error)
}

type TaskUseCase struct {
	repo TaskRepository
}

func NewTaskUseCase(repo TaskRepository) *TaskUseCase {
	return &TaskUseCase{repo: repo}
}

func (uc *TaskUseCase) CreateTask(description, clientID, city string) (string, error) {
	taskID := uc.repo.NextID()

	task := &domain.Task{
		ID:          taskID,
		Description: description,
		ClientID:    clientID,
		City:        city,
		Status:      domain.TaskStatusOpen,
	}

	payload, err := json.Marshal(struct {
		TaskID      string `json:"task_id"`
		Description string `json:"description"`
		ClientID    string `json:"client_id"`
		City        string `json:"city"`
	}{
		TaskID:      taskID,
		Description: description,
		ClientID:    clientID,
		City:        city,
	})
	if err != nil {
		return "", err
	}

	if err := uc.repo.CreateWithEvent(task, natsSubjectTaskCreated, payload); err != nil {
		return "", err
	}

	log.Printf("created task %s with outbox event", taskID)
	return taskID, nil
}

func (uc *TaskUseCase) GetTask(id string) (*domain.Task, error) {
	return uc.repo.GetByID(id)
}

func (uc *TaskUseCase) ListTasks(clientID string) ([]domain.Task, error) {
	return uc.repo.List(clientID)
}

func (uc *TaskUseCase) RejectOffer(taskID, workerID, reason string) (bool, string, int32, error) {
	task, err := uc.repo.GetByID(taskID)
	if err != nil {
		return false, "", 0, err
	}

	// Terminal state guard: failed tasks cannot transition.
	if task.Status == domain.TaskStatusFailed {
		return false, task.Status, task.ReassignmentCount, &domain.ErrInvalidStatus{From: task.Status, To: domain.TaskStatusOpen}
	}

	if workerID != "" {
		task.RejectedWorkerIDs = append(task.RejectedWorkerIDs, workerID)
	}
	task.AssignedWorkerID = ""

	if task.ReassignmentCount >= domain.MaxReassignments {
		task.Status = domain.TaskStatusFailed
		payload, err := json.Marshal(struct {
			TaskID            string `json:"task_id"`
			ClientID          string `json:"client_id"`
			Reason            string `json:"reason"`
			ReassignmentCount int32  `json:"reassignment_count"`
		}{
			TaskID:            task.ID,
			ClientID:          task.ClientID,
			Reason:            "max reassignments exceeded",
			ReassignmentCount: task.ReassignmentCount,
		})
		if err != nil {
			return false, "", 0, err
		}
		if err := uc.repo.UpdateWithEvent(task, natsSubjectTaskFailed, payload); err != nil {
			return false, "", 0, err
		}
		log.Printf("task %s marked failed after %d reassignments", task.ID, task.ReassignmentCount)
		return true, task.Status, task.ReassignmentCount, nil
	}

	task.ReassignmentCount++
	task.Status = domain.TaskStatusOpen

	payload, err := json.Marshal(struct {
		TaskID            string   `json:"task_id"`
		Description       string   `json:"description"`
		ClientID          string   `json:"client_id"`
		City              string   `json:"city"`
		WorkerID          string   `json:"worker_id"`
		Reason            string   `json:"reason"`
		ReassignmentCount int32    `json:"reassignment_count"`
		RejectedWorkerIDs []string `json:"rejected_worker_ids"`
	}{
		TaskID:            task.ID,
		Description:       task.Description,
		ClientID:          task.ClientID,
		City:              task.City,
		WorkerID:          workerID,
		Reason:            reason,
		ReassignmentCount: task.ReassignmentCount,
		RejectedWorkerIDs: task.RejectedWorkerIDs,
	})
	if err != nil {
		return false, "", 0, err
	}

	if err := uc.repo.UpdateWithEvent(task, natsSubjectOfferRejected, payload); err != nil {
		return false, "", 0, err
	}

	log.Printf("task %s offer rejected by %s, triggering reassignment #%d", task.ID, workerID, task.ReassignmentCount)
	return true, task.Status, task.ReassignmentCount, nil
}
