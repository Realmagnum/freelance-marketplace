package handler

import (
	"context"
	"errors"

	taskv1 "github.com/sskorolev/freelance-marketplace/gen/task/v1"
	"github.com/sskorolev/freelance-marketplace/services/task-service/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type TaskUseCase interface {
	CreateTask(description, clientID, city string) (string, error)
	GetTask(id string) (*domain.Task, error)
	ListTasks(clientID string) ([]domain.Task, error)
	AssignWorker(taskID, workerID string) (*domain.Task, error)
	ReassignTask(taskID, workerID string) (*domain.Task, error)
	FailTask(taskID, reason string) (*domain.Task, error)
}

type TaskHandler struct {
	taskv1.UnimplementedTaskServiceServer
	uc TaskUseCase
}

func NewTaskHandler(uc TaskUseCase) *TaskHandler {
	return &TaskHandler{uc: uc}
}

func (h *TaskHandler) CreateTask(ctx context.Context, req *taskv1.CreateTaskRequest) (*taskv1.CreateTaskResponse, error) {
	taskID, err := h.uc.CreateTask(req.GetDescription(), req.GetClientId(), req.GetCity())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "create task: %v", err)
	}
	return &taskv1.CreateTaskResponse{TaskId: taskID}, nil
}

func (h *TaskHandler) GetTask(ctx context.Context, req *taskv1.GetTaskRequest) (*taskv1.GetTaskResponse, error) {
	task, err := h.uc.GetTask(req.GetTaskId())
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "task %s not found", req.GetTaskId())
	}
	return &taskv1.GetTaskResponse{Task: domainToProto(task)}, nil
}

func (h *TaskHandler) ListTasks(ctx context.Context, req *taskv1.ListTasksRequest) (*taskv1.ListTasksResponse, error) {
	tasks, err := h.uc.ListTasks(req.GetClientId())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "list tasks: %v", err)
	}

	protoTasks := make([]*taskv1.Task, 0, len(tasks))
	for i := range tasks {
		protoTasks = append(protoTasks, domainToProto(&tasks[i]))
	}
	return &taskv1.ListTasksResponse{Tasks: protoTasks}, nil
}

func (h *TaskHandler) AssignWorker(_ context.Context, req *taskv1.AssignWorkerRequest) (*taskv1.AssignWorkerResponse, error) {
	task, err := h.uc.AssignWorker(req.GetTaskId(), req.GetWorkerId())
	if err != nil {
		return nil, taskErrorToGRPC(err)
	}
	return &taskv1.AssignWorkerResponse{Task: domainToProto(task)}, nil
}

func (h *TaskHandler) ReassignTask(_ context.Context, req *taskv1.ReassignTaskRequest) (*taskv1.ReassignTaskResponse, error) {
	task, err := h.uc.ReassignTask(req.GetTaskId(), req.GetWorkerId())
	if err != nil {
		return nil, taskErrorToGRPC(err)
	}
	return &taskv1.ReassignTaskResponse{Task: domainToProto(task)}, nil
}

func (h *TaskHandler) FailTask(_ context.Context, req *taskv1.FailTaskRequest) (*taskv1.FailTaskResponse, error) {
	task, err := h.uc.FailTask(req.GetTaskId(), req.GetReason())
	if err != nil {
		return nil, taskErrorToGRPC(err)
	}
	return &taskv1.FailTaskResponse{Task: domainToProto(task)}, nil
}

func taskErrorToGRPC(err error) error {
	var invalidStatus *domain.ErrInvalidStatus
	var limitExceeded *domain.ErrReassignmentLimitExceeded
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.As(err, &invalidStatus), errors.As(err, &limitExceeded):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, err.Error())
	}
}

func domainToProto(t *domain.Task) *taskv1.Task {
	return &taskv1.Task{
		Id:                t.ID,
		Description:       t.Description,
		ClientId:          t.ClientID,
		City:              t.City,
		Status:            t.Status,
		AssignedWorkerId:  t.AssignedWorkerID,
		ReassignmentCount: t.ReassignmentCount,
	}
}
