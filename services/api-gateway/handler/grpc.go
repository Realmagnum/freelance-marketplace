package handler

import (
	"context"
	"os"

	gatewayv1 "github.com/sskorolev/freelance-marketplace/gen/api-gateway/v1"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type GatewayUseCase interface {
	CreateTask(ctx context.Context, params domain.CreateTaskParams) (string, error)
	GetTask(ctx context.Context, taskID string) (*domain.Task, error)
	ListTasks(ctx context.Context, clientID string) ([]domain.Task, error)
	RejectOffer(ctx context.Context, params domain.RejectOfferParams) (*domain.RejectOfferResult, error)
}

type GatewayGRPCHandler struct {
	gatewayv1.UnimplementedGatewayServiceServer
	uc       GatewayUseCase
	verifier TokenVerifier
}

func NewGatewayGRPCHandler(uc GatewayUseCase) *GatewayGRPCHandler {
	return NewGatewayGRPCHandlerWithAuth(uc, NewHMACTokenVerifier(os.Getenv("JWT_SECRET")))
}

func NewGatewayGRPCHandlerWithAuth(uc GatewayUseCase, verifier TokenVerifier) *GatewayGRPCHandler {
	return &GatewayGRPCHandler{
		uc:       uc,
		verifier: verifier,
	}
}

func (h *GatewayGRPCHandler) CreateTask(ctx context.Context, req *gatewayv1.CreateTaskRequest) (*gatewayv1.CreateTaskResponse, error) {
	taskID, err := h.uc.CreateTask(ctx, domain.CreateTaskParams{
		Description: req.GetDescription(),
		ClientID:    req.GetClientId(),
		City:        req.GetCity(),
	})
	if err != nil {
		return nil, err
	}
	return &gatewayv1.CreateTaskResponse{TaskId: taskID}, nil
}

func (h *GatewayGRPCHandler) GetTask(ctx context.Context, req *gatewayv1.GetTaskRequest) (*gatewayv1.GetTaskResponse, error) {
	task, err := h.uc.GetTask(ctx, req.GetTaskId())
	if err != nil {
		return nil, err
	}
	return &gatewayv1.GetTaskResponse{
		TaskId:            task.ID,
		Description:       task.Description,
		Status:            task.Status,
		AssignedWorkerId:  task.AssignedWorkerID,
		ReassignmentCount: task.ReassignmentCount,
	}, nil
}

func (h *GatewayGRPCHandler) ListTasks(ctx context.Context, req *gatewayv1.ListTasksRequest) (*gatewayv1.ListTasksResponse, error) {
	tasks, err := h.uc.ListTasks(ctx, req.GetClientId())
	if err != nil {
		return nil, err
	}
	protoTasks := make([]*gatewayv1.Task, 0, len(tasks))
	for _, t := range tasks {
		protoTasks = append(protoTasks, &gatewayv1.Task{
			Id:                t.ID,
			Description:       t.Description,
			Status:            t.Status,
			AssignedWorkerId:  t.AssignedWorkerID,
			ReassignmentCount: t.ReassignmentCount,
		})
	}
	return &gatewayv1.ListTasksResponse{Tasks: protoTasks}, nil
}

func (h *GatewayGRPCHandler) RejectOffer(ctx context.Context, req *gatewayv1.RejectOfferRequest) (*gatewayv1.RejectOfferResponse, error) {
	if h.verifier == nil {
		return nil, status.Error(codes.Unauthenticated, "unauthorized")
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "missing authorization metadata")
	}
	authValues := md.Get("authorization")
	if len(authValues) == 0 {
		return nil, status.Error(codes.Unauthenticated, "missing authorization token")
	}
	workerID, err := h.verifier.VerifyBearerHeader(authValues[0])
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid authorization token")
	}
	if req.GetWorkerId() != "" && req.GetWorkerId() != workerID {
		return nil, status.Error(codes.PermissionDenied, "worker_id does not match authenticated identity")
	}

	res, err := h.uc.RejectOffer(ctx, domain.RejectOfferParams{
		TaskID:   req.GetTaskId(),
		WorkerID: workerID,
		Reason:   req.GetReason(),
	})
	if err != nil {
		return nil, err
	}
	return &gatewayv1.RejectOfferResponse{
		TaskId:                res.TaskID,
		Status:                res.Status,
		ReassignmentCount:     res.ReassignmentCount,
		ReassignmentTriggered: res.ReassignmentTriggered,
	}, nil
}
