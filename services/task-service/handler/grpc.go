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
	RejectOffer(taskID, workerID, reason string) (domain.RejectOfferResult, error)
}

type TaskHandler struct {
	taskv1.UnimplementedTaskServiceServer
	uc TaskUseCase
}

func NewTaskHandler(uc TaskUseCase) *TaskHandler {
	return &TaskHandler{uc: uc}
}

func (h *TaskHandler) CreateTask(_ context.Context, req *taskv1.CreateTaskRequest) (*taskv1.CreateTaskResponse, error) {
	taskID, err := h.uc.CreateTask(req.GetDescription(), req.GetClientId(), req.GetCity())
	if err != nil {
		return nil, domainToGRPCError(err)
	}
	return &taskv1.CreateTaskResponse{TaskId: taskID}, nil
}

func (h *TaskHandler) GetTask(_ context.Context, req *taskv1.GetTaskRequest) (*taskv1.GetTaskResponse, error) {
	task, err := h.uc.GetTask(req.GetTaskId())
	if err != nil {
		return nil, domainToGRPCError(err)
	}
	return &taskv1.GetTaskResponse{Task: domainToProto(task)}, nil
}

func (h *TaskHandler) ListTasks(_ context.Context, req *taskv1.ListTasksRequest) (*taskv1.ListTasksResponse, error) {
	tasks, err := h.uc.ListTasks(req.GetClientId())
	if err != nil {
		return nil, domainToGRPCError(err)
	}

	protoTasks := make([]*taskv1.Task, 0, len(tasks))
	for i := range tasks {
		protoTasks = append(protoTasks, domainToProto(&tasks[i]))
	}
	return &taskv1.ListTasksResponse{Tasks: protoTasks}, nil
}

func (h *TaskHandler) RejectOffer(_ context.Context, req *taskv1.RejectOfferRequest) (*taskv1.RejectOfferResponse, error) {
	res, err := h.uc.RejectOffer(req.GetTaskId(), req.GetWorkerId(), req.GetReason())
	if err != nil {
		return nil, domainToGRPCError(err)
	}
	return &taskv1.RejectOfferResponse{
		TaskId:                res.TaskID,
		Status:                res.Status,
		ReassignmentCount:     res.ReassignmentCount,
		ReassignmentTriggered: res.ReassignmentTriggered,
	}, nil
}

func domainToGRPCError(err error) error {
	var (
		invalidArg *domain.ErrInvalidArgument
		notFound   *domain.ErrNotFound
		mismatch   *domain.ErrWorkerMismatch
		invalidSt  *domain.ErrInvalidStatus
	)
	switch {
	case errors.As(err, &invalidArg):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.As(err, &notFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.As(err, &mismatch):
		return status.Error(codes.PermissionDenied, err.Error())
	case errors.As(err, &invalidSt):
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
		RejectedWorkerIds: append([]string(nil), t.RejectedWorkerIDs...),
	}
}
