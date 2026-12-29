package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	gatewayv1 "github.com/sskorolev/freelance-marketplace/gen/api-gateway/v1"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/domain"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/handler"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const testJWTSecret = "unit-test-ephemeral-signing-key"

type mockGatewayUseCase struct {
	getTaskResp    *domain.Task
	listTasksResp  []domain.Task
	rejectResp     *domain.RejectOfferResult
	rejectErr      error
	rejectCalls    int
	lastRejectArgs domain.RejectOfferParams
}

func (m *mockGatewayUseCase) CreateTask(_ context.Context, _ domain.CreateTaskParams) (string, error) {
	return "task-10", nil
}

func (m *mockGatewayUseCase) GetTask(_ context.Context, _ string) (*domain.Task, error) {
	if m.getTaskResp == nil {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return m.getTaskResp, nil
}

func (m *mockGatewayUseCase) ListTasks(_ context.Context, _ string) ([]domain.Task, error) {
	return m.listTasksResp, nil
}

func (m *mockGatewayUseCase) RejectOffer(_ context.Context, params domain.RejectOfferParams) (*domain.RejectOfferResult, error) {
	m.rejectCalls++
	m.lastRejectArgs = params
	if m.rejectErr != nil {
		return nil, m.rejectErr
	}
	return m.rejectResp, nil
}

func mustSign(t *testing.T, sub string, exp time.Time) string {
	t.Helper()
	tok, err := handler.SignHS256Token(testJWTSecret, sub, exp)
	if err != nil {
		t.Fatalf("SignHS256Token: %v", err)
	}
	return tok
}

// Covers EC-GW-001: unauthenticated / invalid / expired Bearer JWT returns 401 Unauthorized.
func TestRejectOffer_AuthRequired401(t *testing.T) {
	uc := &mockGatewayUseCase{}
	mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, handler.NewHMACTokenVerifier(testJWTSecret)))

	expiredTok := mustSign(t, "w1", time.Now().Add(-time.Minute))
	badSecretTok, _ := handler.SignHS256Token("wrong-secret", "w1", time.Now().Add(time.Hour))

	cases := []struct {
		name string
		auth string
	}{
		{"missing header", ""},
		{"non-bearer", "Basic abc"},
		{"malformed jwt", "Bearer not.a.valid.jwt"},
		{"wrong secret", "Bearer " + badSecretTok},
		{"expired token", "Bearer " + expiredTok},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-1/reject", bytes.NewBufferString(`{"reason":"busy"}`))
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("got status %d, want 401", rec.Code)
			}
		})
	}
	if uc.rejectCalls != 0 {
		t.Fatalf("downstream RejectOffer called %d times for unauthenticated requests, want 0", uc.rejectCalls)
	}
}

// Covers EC-GW-002: body worker_id spoofing different worker than JWT sub returns 403 Forbidden.
func TestRejectOffer_BodyWorkerIDSpoofingReturns403(t *testing.T) {
	uc := &mockGatewayUseCase{}
	mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, handler.NewHMACTokenVerifier(testJWTSecret)))

	tok := mustSign(t, "w1", time.Now().Add(time.Hour))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-1/reject", bytes.NewBufferString(`{"worker_id":"w2","reason":"spoof"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got status %d, want 403", rec.Code)
	}
	if uc.rejectCalls != 0 {
		t.Fatalf("spoofed request reached downstream usecase")
	}
}

// Covers EC-GW-003: gRPC error code mapping (403/404/409) and happy path using JWT sub (HTTP + gRPC).
func TestRejectOffer_ErrorMappingAndHappyPath(t *testing.T) {
	verifier := handler.NewHMACTokenVerifier(testJWTSecret)
	tok := mustSign(t, "w3", time.Now().Add(time.Hour))

	errCases := []struct {
		name     string
		grpcErr  error
		wantHTTP int
	}{
		{"permission denied", status.Error(codes.PermissionDenied, "not assigned"), http.StatusForbidden},
		{"not found", status.Error(codes.NotFound, "missing"), http.StatusNotFound},
		{"invalid state", status.Error(codes.FailedPrecondition, "already failed"), http.StatusConflict},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			uc := &mockGatewayUseCase{rejectErr: tc.grpcErr}
			mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, verifier))
			req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-1/reject", bytes.NewBufferString(`{"reason":"busy"}`))
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantHTTP {
				t.Errorf("got status %d, want %d", rec.Code, tc.wantHTTP)
			}
		})
	}

	t.Run("happy path threads trusted sub", func(t *testing.T) {
		uc := &mockGatewayUseCase{
			rejectResp: &domain.RejectOfferResult{
				TaskID: "task-1", Status: "open", ReassignmentCount: 1, ReassignmentTriggered: true,
			},
		}
		mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, verifier))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-1/reject", bytes.NewBufferString(`{"reason":"unavailable"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("got status %d, want 200", rec.Code)
		}
		if uc.lastRejectArgs.WorkerID != "w3" || uc.lastRejectArgs.TaskID != "task-1" || uc.lastRejectArgs.Reason != "unavailable" {
			t.Fatalf("unexpected forwarded params: %+v", uc.lastRejectArgs)
		}
		var body struct {
			TaskID                string `json:"task_id"`
			Status                string `json:"status"`
			ReassignmentCount     int32  `json:"reassignment_count"`
			ReassignmentTriggered bool   `json:"reassignment_triggered"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if body.Status != "open" || body.ReassignmentCount != 1 || !body.ReassignmentTriggered {
			t.Fatalf("unexpected JSON response: %+v", body)
		}

		// Verify gRPC handler RejectOffer enforces Bearer metadata as well
		grpcH := handler.NewGatewayGRPCHandlerWithAuth(uc, verifier)
		if _, err := grpcH.RejectOffer(context.Background(), &gatewayv1.RejectOfferRequest{TaskId: "task-1"}); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("expected Unauthenticated without metadata, got %v", err)
		}
		authCtx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+tok))
		grpcResp, err := grpcH.RejectOffer(authCtx, &gatewayv1.RejectOfferRequest{TaskId: "task-1", Reason: "busy"})
		if err != nil || grpcResp.GetReassignmentCount() != 1 || !grpcResp.GetReassignmentTriggered() {
			t.Fatalf("gRPC RejectOffer failed: resp=%+v err=%v", grpcResp, err)
		}
	})
}

// Covers EC-GW-004: GetTask and ListTasks thread reassignment_count and failed status.
func TestGetAndListTasks_ThreadReassignmentCountAndFailedStatus(t *testing.T) {
	uc := &mockGatewayUseCase{
		getTaskResp: &domain.Task{
			ID: "task-1", Description: "Go", Status: "failed", AssignedWorkerID: "", ReassignmentCount: 3,
		},
		listTasksResp: []domain.Task{
			{ID: "task-1", Description: "Go", Status: "failed", AssignedWorkerID: "", ReassignmentCount: 3},
		},
	}
	mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, handler.NewHMACTokenVerifier(testJWTSecret)))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/task-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GetTask status=%d, want 200", rec.Code)
	}
	var detail struct {
		Status            string `json:"status"`
		ReassignmentCount int32  `json:"reassignment_count"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if detail.Status != "failed" || detail.ReassignmentCount != 3 {
		t.Fatalf("GetTask missing threaded fields: %+v", detail)
	}

	recList := httptest.NewRecorder()
	mux.ServeHTTP(recList, httptest.NewRequest(http.MethodGet, "/api/v1/tasks?client_id=client-1", nil))
	if recList.Code != http.StatusOK {
		t.Fatalf("ListTasks status=%d, want 200", recList.Code)
	}
	var listBody struct {
		Tasks []struct {
			Status            string `json:"status"`
			ReassignmentCount int32  `json:"reassignment_count"`
		} `json:"tasks"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listBody)
	if len(listBody.Tasks) != 1 || listBody.Tasks[0].Status != "failed" || listBody.Tasks[0].ReassignmentCount != 3 {
		t.Fatalf("ListTasks missing threaded fields: %+v", listBody)
	}
}

// Covers EC-GW-005 & API P95 SLO (< 200 ms).
func TestHealthEndpoint_AndAPIP95Latency(t *testing.T) {
	uc := &mockGatewayUseCase{
		rejectResp: &domain.RejectOfferResult{TaskID: "task-1", Status: "open", ReassignmentCount: 1, ReassignmentTriggered: true},
	}
	verifier := handler.NewHMACTokenVerifier(testJWTSecret)
	mux := handler.NewRouter(handler.NewGatewayHTTPHandlerWithAuth(uc, verifier))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health status=%d, want 200", rec.Code)
	}

	tok := mustSign(t, "w1", time.Now().Add(time.Hour))
	const samples = 50
	durations := make([]time.Duration, samples)
	for i := 0; i < samples; i++ {
		start := time.Now()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/task-1/reject", bytes.NewBufferString(`{"reason":"busy"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, req)
		durations[i] = time.Since(start)
		if r.Code != http.StatusOK {
			t.Fatalf("sample %d: status=%d", i, r.Code)
		}
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95 := durations[(samples*95/100)-1]
	t.Logf("api-gateway in-process RejectOffer P95 latency = %v (target < 200ms)", p95)
	if p95 >= 200*time.Millisecond {
		t.Fatalf("API P95 latency %v exceeded 200ms SLO", p95)
	}
}
