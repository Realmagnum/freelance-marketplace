package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/sskorolev/freelance-marketplace/services/api-gateway/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type GatewayHTTPHandler struct {
	uc       GatewayUseCase
	verifier TokenVerifier
}

func NewGatewayHTTPHandler(uc GatewayUseCase) *GatewayHTTPHandler {
	return NewGatewayHTTPHandlerWithAuth(uc, NewHMACTokenVerifier(os.Getenv("JWT_SECRET")))
}

func NewGatewayHTTPHandlerWithAuth(uc GatewayUseCase, verifier TokenVerifier) *GatewayHTTPHandler {
	return &GatewayHTTPHandler{
		uc:       uc,
		verifier: verifier,
	}
}

func NewRouter(h *GatewayHTTPHandler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", h.HandleHealth)
	mux.HandleFunc("/api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.HandleCreateTask(w, r)
			return
		}
		h.HandleListTasks(w, r)
	})
	mux.HandleFunc("/api/v1/tasks/", h.HandleTasksSubroute)
	return mux
}

func (h *GatewayHTTPHandler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (h *GatewayHTTPHandler) HandleTasksSubroute(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/"), "/")
	if trimmed == "" {
		http.Error(w, "task_id is required", http.StatusBadRequest)
		return
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) == 2 && parts[1] == "reject" {
		h.HandleRejectOffer(w, r, parts[0])
		return
	}
	if len(parts) == 1 {
		h.HandleGetTask(w, r)
		return
	}
	http.NotFound(w, r)
}

func (h *GatewayHTTPHandler) HandleCreateTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Description string `json:"description"`
		ClientID    string `json:"client_id"`
		City        string `json:"city"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	taskID, err := h.uc.CreateTask(r.Context(), domain.CreateTaskParams{
		Description: body.Description,
		ClientID:    body.ClientID,
		City:        body.City,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"task_id": taskID})
}

func (h *GatewayHTTPHandler) HandleGetTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/"), "/")
	taskID := parts[0]
	if taskID == "" {
		http.Error(w, "task_id is required", http.StatusBadRequest)
		return
	}
	task, err := h.uc.GetTask(r.Context(), taskID)
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"task_id":            task.ID,
		"description":        task.Description,
		"status":             task.Status,
		"assigned_worker_id": task.AssignedWorkerID,
		"reassignment_count": task.ReassignmentCount,
	})
}

func (h *GatewayHTTPHandler) HandleListTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clientID := r.URL.Query().Get("client_id")
	tasks, err := h.uc.ListTasks(r.Context(), clientID)
	if err != nil {
		writeGRPCError(w, err)
		return
	}
	type taskJSON struct {
		ID                string `json:"id"`
		Description       string `json:"description"`
		Status            string `json:"status"`
		AssignedWorkerID  string `json:"assigned_worker_id"`
		ReassignmentCount int32  `json:"reassignment_count"`
	}
	result := make([]taskJSON, 0, len(tasks))
	for _, t := range tasks {
		result = append(result, taskJSON{
			ID:                t.ID,
			Description:       t.Description,
			Status:            t.Status,
			AssignedWorkerID:  t.AssignedWorkerID,
			ReassignmentCount: t.ReassignmentCount,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"tasks": result})
}

func (h *GatewayHTTPHandler) HandleRejectOffer(w http.ResponseWriter, r *http.Request, taskID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.verifier == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	workerID, err := h.verifier.VerifyBearerHeader(r.Header.Get("Authorization"))
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if taskID == "" {
		http.Error(w, "task_id is required", http.StatusBadRequest)
		return
	}

	var body struct {
		WorkerID string `json:"worker_id"`
		Reason   string `json:"reason"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
	}
	if body.WorkerID != "" && body.WorkerID != workerID {
		http.Error(w, "worker_id does not match authenticated identity", http.StatusForbidden)
		return
	}

	res, err := h.uc.RejectOffer(r.Context(), domain.RejectOfferParams{
		TaskID:   taskID,
		WorkerID: workerID,
		Reason:   body.Reason,
	})
	if err != nil {
		writeGRPCError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]any{
		"task_id":                res.TaskID,
		"status":                 res.Status,
		"reassignment_count":     res.ReassignmentCount,
		"reassignment_triggered": res.ReassignmentTriggered,
	})
}

func writeGRPCError(w http.ResponseWriter, err error) {
	st, ok := status.FromError(err)
	if !ok {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	switch st.Code() {
	case codes.InvalidArgument:
		http.Error(w, st.Message(), http.StatusBadRequest)
	case codes.Unauthenticated:
		http.Error(w, st.Message(), http.StatusUnauthorized)
	case codes.PermissionDenied:
		http.Error(w, st.Message(), http.StatusForbidden)
	case codes.NotFound:
		http.Error(w, st.Message(), http.StatusNotFound)
	case codes.FailedPrecondition:
		http.Error(w, st.Message(), http.StatusConflict)
	default:
		http.Error(w, st.Message(), http.StatusInternalServerError)
	}
}
