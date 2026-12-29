package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	geov1 "github.com/sskorolev/freelance-marketplace/gen/geo/v1"
	portfoliov1 "github.com/sskorolev/freelance-marketplace/gen/portfolio/v1"
	reviewv1 "github.com/sskorolev/freelance-marketplace/gen/review/v1"
	skillanalyzerv1 "github.com/sskorolev/freelance-marketplace/gen/skill-analyzer/v1"
	taskv1 "github.com/sskorolev/freelance-marketplace/gen/task/v1"
	verificationv1 "github.com/sskorolev/freelance-marketplace/gen/verification/v1"
	workerfacadev1 "github.com/sskorolev/freelance-marketplace/gen/worker-facade/v1"
	workerprofilev1 "github.com/sskorolev/freelance-marketplace/gen/worker-profile/v1"

	gwgateway "github.com/sskorolev/freelance-marketplace/services/api-gateway/gateway"
	gwhandler "github.com/sskorolev/freelance-marketplace/services/api-gateway/handler"
	gwusecase "github.com/sskorolev/freelance-marketplace/services/api-gateway/usecase"

	geohandler "github.com/sskorolev/freelance-marketplace/services/geo-service/handler"
	georepo "github.com/sskorolev/freelance-marketplace/services/geo-service/repository"
	geousecase "github.com/sskorolev/freelance-marketplace/services/geo-service/usecase"

	matchdomain "github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	matchgateway "github.com/sskorolev/freelance-marketplace/services/matching-service/gateway"
	matchrepo "github.com/sskorolev/freelance-marketplace/services/matching-service/repository"
	matchusecase "github.com/sskorolev/freelance-marketplace/services/matching-service/usecase"

	notifdomain "github.com/sskorolev/freelance-marketplace/services/notification-service/domain"
	notifrepo "github.com/sskorolev/freelance-marketplace/services/notification-service/repository"
	notifusecase "github.com/sskorolev/freelance-marketplace/services/notification-service/usecase"

	portfhandler "github.com/sskorolev/freelance-marketplace/services/portfolio-service/handler"
	portfrepo "github.com/sskorolev/freelance-marketplace/services/portfolio-service/repository"
	portfusecase "github.com/sskorolev/freelance-marketplace/services/portfolio-service/usecase"

	revhandler "github.com/sskorolev/freelance-marketplace/services/review-service/handler"
	revrepo "github.com/sskorolev/freelance-marketplace/services/review-service/repository"
	revusecase "github.com/sskorolev/freelance-marketplace/services/review-service/usecase"

	sahandler "github.com/sskorolev/freelance-marketplace/services/skill-analyzer/handler"
	sausecase "github.com/sskorolev/freelance-marketplace/services/skill-analyzer/usecase"

	taskdomain "github.com/sskorolev/freelance-marketplace/services/task-service/domain"
	taskhandler "github.com/sskorolev/freelance-marketplace/services/task-service/handler"
	taskrepo "github.com/sskorolev/freelance-marketplace/services/task-service/repository"
	taskusecase "github.com/sskorolev/freelance-marketplace/services/task-service/usecase"

	verhandler "github.com/sskorolev/freelance-marketplace/services/verification-service/handler"
	verrepo "github.com/sskorolev/freelance-marketplace/services/verification-service/repository"
	verusecase "github.com/sskorolev/freelance-marketplace/services/verification-service/usecase"

	wfgateway "github.com/sskorolev/freelance-marketplace/services/worker-facade/gateway"
	wfhandler "github.com/sskorolev/freelance-marketplace/services/worker-facade/handler"
	wfusecase "github.com/sskorolev/freelance-marketplace/services/worker-facade/usecase"

	wphandler "github.com/sskorolev/freelance-marketplace/services/worker-profile/handler"
	wprepo "github.com/sskorolev/freelance-marketplace/services/worker-profile/repository"
	wpusecase "github.com/sskorolev/freelance-marketplace/services/worker-profile/usecase"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

const integrationJWTSecret = "integration-ephemeral-signing-key"

type countingSkillAnalyzer struct {
	inner matchusecase.SkillAnalyzer
	calls int
}

func (c *countingSkillAnalyzer) AnalyzeText(ctx context.Context, text string) (matchdomain.AnalysisResult, error) {
	c.calls++
	return c.inner.AnalyzeText(ctx, text)
}

type countingGeoProvider struct {
	inner      matchusecase.DistanceProvider
	batchCalls int
}

func (c *countingGeoProvider) GetDistancesBatch(ctx context.Context, pairs []matchdomain.CityPair) ([]matchdomain.DistanceResult, error) {
	c.batchCalls++
	return c.inner.GetDistancesBatch(ctx, pairs)
}

type integrationHarness struct {
	mux         *http.ServeMux
	taskRepo    *taskrepo.MemoryTaskRepository
	taskUC      *taskusecase.TaskUseCase
	matchRepo   *matchrepo.MemoryMatchRepository
	matchUC     *matchusecase.MatchingUseCase
	notifRepo   *notifrepo.MemoryNotificationRepository
	notifUC     *notifusecase.NotificationUseCase
	saCounter   *countingSkillAnalyzer
	geoCounter  *countingGeoProvider
	cleanupFunc func()
}

func startGRPCServer(t *testing.T, register func(*grpc.Server)) (*grpc.ClientConn, func()) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	register(srv)
	go func() { _ = srv.Serve(lis) }()

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("bufconn dial failed: %v", err)
	}
	return conn, func() {
		_ = conn.Close()
		srv.Stop()
		_ = lis.Close()
	}
}

func newIntegrationHarness(t *testing.T) *integrationHarness {
	t.Helper()
	var cleanups []func()

	// Closed worker sub-services (reachable only through worker-facade)
	wpConn, c1 := startGRPCServer(t, func(s *grpc.Server) {
		workerprofilev1.RegisterWorkerProfileServiceServer(s, wphandler.NewGRPCHandler(wpusecase.NewProfileUseCase(wprepo.NewMemoryRepository())))
	})
	cleanups = append(cleanups, c1)

	pfConn, c2 := startGRPCServer(t, func(s *grpc.Server) {
		portfoliov1.RegisterPortfolioServiceServer(s, portfhandler.NewPortfolioHandler(portfusecase.NewPortfolioUseCase(portfrepo.NewMemoryRepository())))
	})
	cleanups = append(cleanups, c2)

	verConn, c3 := startGRPCServer(t, func(s *grpc.Server) {
		verificationv1.RegisterVerificationServiceServer(s, verhandler.NewGRPCHandler(verusecase.NewVerificationUseCase(verrepo.NewMemoryRepository())))
	})
	cleanups = append(cleanups, c3)

	// Worker facade
	wfConn, c4 := startGRPCServer(t, func(s *grpc.Server) {
		wfUC := wfusecase.NewFacadeUseCase(
			wfgateway.NewProfileGateway(workerprofilev1.NewWorkerProfileServiceClient(wpConn)),
			wfgateway.NewPortfolioGateway(portfoliov1.NewPortfolioServiceClient(pfConn)),
			wfgateway.NewVerificationGateway(verificationv1.NewVerificationServiceClient(verConn)),
		)
		workerfacadev1.RegisterWorkerFacadeServiceServer(s, wfhandler.NewFacadeHandler(wfUC))
	})
	cleanups = append(cleanups, c4)

	// Review, SkillAnalyzer, Geo services
	revConn, c5 := startGRPCServer(t, func(s *grpc.Server) {
		reviewv1.RegisterReviewServiceServer(s, revhandler.NewReviewHandler(revusecase.NewReviewUseCase(revrepo.NewMemoryReviewRepository())))
	})
	cleanups = append(cleanups, c5)

	saConn, c6 := startGRPCServer(t, func(s *grpc.Server) {
		skillanalyzerv1.RegisterSkillAnalyzerServiceServer(s, sahandler.NewSkillAnalyzerHandler(sausecase.NewAnalyzerUseCase()))
	})
	cleanups = append(cleanups, c6)

	geoConn, c7 := startGRPCServer(t, func(s *grpc.Server) {
		geov1.RegisterGeoServiceServer(s, geohandler.NewGeoHandler(geousecase.NewGeoUseCase(georepo.NewMemoryRepo())))
	})
	cleanups = append(cleanups, c7)

	// Task service (gRPC)
	tRepo := taskrepo.NewMemoryTaskRepository()
	tUC := taskusecase.NewTaskUseCase(tRepo)
	taskConn, c8 := startGRPCServer(t, func(s *grpc.Server) {
		taskv1.RegisterTaskServiceServer(s, taskhandler.NewTaskHandler(tUC))
	})
	cleanups = append(cleanups, c8)

	// API Gateway HTTP router wired to real TaskService gRPC
	gwUC := gwusecase.NewGatewayUseCase(gwgateway.NewTaskGateway(taskv1.NewTaskServiceClient(taskConn)))
	verifier := gwhandler.NewHMACTokenVerifier(integrationJWTSecret)
	mux := gwhandler.NewRouter(gwhandler.NewGatewayHTTPHandlerWithAuth(gwUC, verifier))

	// Matching service wired to real downstream gRPC clients
	mRepo := matchrepo.NewMemoryMatchRepository()
	saCounter := &countingSkillAnalyzer{inner: matchgateway.NewSkillAnalyzerGateway(skillanalyzerv1.NewSkillAnalyzerServiceClient(saConn))}
	geoCounter := &countingGeoProvider{inner: matchgateway.NewGeoGateway(geov1.NewGeoServiceClient(geoConn))}
	mUC := matchusecase.NewMatchingUseCase(
		mRepo,
		saCounter,
		matchgateway.NewWorkerFacadeGateway(workerfacadev1.NewWorkerFacadeServiceClient(wfConn)),
		matchgateway.NewReviewGateway(reviewv1.NewReviewServiceClient(revConn)),
		geoCounter,
	)

	// Notification service
	nRepo := notifrepo.NewMemoryNotificationRepository()
	nUC := notifusecase.NewNotificationUseCase(nRepo, nRepo)

	return &integrationHarness{
		mux:        mux,
		taskRepo:   tRepo,
		taskUC:     tUC,
		matchRepo:  mRepo,
		matchUC:    mUC,
		notifRepo:  nRepo,
		notifUC:    nUC,
		saCounter:  saCounter,
		geoCounter: geoCounter,
		cleanupFunc: func() {
			for i := len(cleanups) - 1; i >= 0; i-- {
				cleanups[i]()
			}
		},
	}
}

// pumpAllEvents routes outbox events between services using the exact NATS subjects and JSON contracts.
func (h *integrationHarness) pumpAllEvents(t *testing.T) {
	t.Helper()
	for round := 0; round < 20; round++ {
		progressed := false

		for _, e := range h.taskRepo.PollEvents() {
			h.taskRepo.MarkPublished(e.ID)
			progressed = true
			switch e.Subject {
			case taskusecase.NATSSubjectTaskCreated:
				var p struct {
					TaskID      string `json:"task_id"`
					Description string `json:"description"`
					ClientID    string `json:"client_id"`
					City        string `json:"city"`
				}
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatalf("unmarshal task.created: %v", err)
				}
				h.matchUC.ProcessTaskCreated(matchdomain.TaskCreatedEvent{
					TaskID: p.TaskID, Description: p.Description, ClientID: p.ClientID, City: p.City,
				})
			case taskusecase.NATSSubjectOfferRejected:
				var p struct {
					EventID           string   `json:"event_id"`
					TaskID            string   `json:"task_id"`
					ClientID          string   `json:"client_id"`
					Description       string   `json:"description"`
					City              string   `json:"city"`
					RejectedWorkerID  string   `json:"rejected_worker_id"`
					RejectedWorkerIDs []string `json:"rejected_worker_ids"`
					ReassignmentCount int32    `json:"reassignment_count"`
					Reason            string   `json:"reason"`
				}
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatalf("unmarshal task.offer.rejected: %v", err)
				}
				h.matchUC.ProcessOfferRejected(matchdomain.OfferRejectedEvent{
					EventID: p.EventID, TaskID: p.TaskID, ClientID: p.ClientID, Description: p.Description,
					City: p.City, RejectedWorkerID: p.RejectedWorkerID, RejectedWorkerIDs: p.RejectedWorkerIDs,
					ReassignmentCount: p.ReassignmentCount, Reason: p.Reason,
				})
			case taskusecase.NATSSubjectTaskFailed:
				var p struct {
					EventID           string   `json:"event_id"`
					TaskID            string   `json:"task_id"`
					ClientID          string   `json:"client_id"`
					Reason            string   `json:"reason"`
					ReassignmentCount int32    `json:"reassignment_count"`
					RejectedWorkerIDs []string `json:"rejected_worker_ids"`
				}
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatalf("unmarshal task.failed: %v", err)
				}
				if err := h.notifUC.HandleTaskFailed(notifdomain.TaskFailedEvent{
					EventID: p.EventID, TaskID: p.TaskID, ClientID: p.ClientID,
					Reason: p.Reason, ReassignmentCount: p.ReassignmentCount, RejectedWorkerIDs: p.RejectedWorkerIDs,
				}); err != nil {
					t.Fatalf("HandleTaskFailed: %v", err)
				}
			default:
				t.Fatalf("unexpected task-service outbox subject %q", e.Subject)
			}
		}

		for _, e := range h.matchRepo.PollEvents() {
			h.matchRepo.MarkPublished(e.ID)
			progressed = true
			switch e.Subject {
			case matchusecase.NATSSubjectMatchFound:
				var p struct {
					MatchID          string `json:"match_id"`
					TaskID           string `json:"task_id"`
					ClientID         string `json:"client_id"`
					WorkerID         string `json:"worker_id"`
					WorkerName       string `json:"worker_name"`
					Attempt          int32  `json:"attempt"`
					IsReassignment   bool   `json:"is_reassignment"`
					PreviousWorkerID string `json:"previous_worker_id"`
				}
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatalf("unmarshal match.found: %v", err)
				}
				h.taskUC.HandleMatchFound(taskdomain.MatchFoundEvent{
					MatchID: p.MatchID, TaskID: p.TaskID, ClientID: p.ClientID,
					WorkerID: p.WorkerID, WorkerName: p.WorkerName, Attempt: p.Attempt,
					IsReassignment: p.IsReassignment, PreviousWorkerID: p.PreviousWorkerID,
				})
				if err := h.notifUC.HandleMatchFound(notifdomain.MatchFoundEvent{
					MatchID: p.MatchID, TaskID: p.TaskID, ClientID: p.ClientID,
					WorkerID: p.WorkerID, WorkerName: p.WorkerName, Attempt: p.Attempt,
					IsReassignment: p.IsReassignment, PreviousWorkerID: p.PreviousWorkerID,
				}); err != nil {
					t.Fatalf("HandleMatchFound: %v", err)
				}
			case matchusecase.NATSSubjectMatchFailed:
				var p struct {
					MatchID  string `json:"match_id"`
					TaskID   string `json:"task_id"`
					ClientID string `json:"client_id"`
					Attempt  int32  `json:"attempt"`
					Reason   string `json:"reason"`
				}
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatalf("unmarshal match.failed: %v", err)
				}
				h.taskUC.HandleMatchFailed(taskdomain.MatchFailedEvent{
					MatchID: p.MatchID, TaskID: p.TaskID, ClientID: p.ClientID,
					Attempt: p.Attempt, Reason: p.Reason,
				})
			default:
				t.Fatalf("unexpected matching-service outbox subject %q", e.Subject)
			}
		}

		if !progressed {
			return
		}
	}
	t.Fatalf("event pump exceeded 20 rounds (possible infinite loop)")
}

func (h *integrationHarness) rejectViaHTTP(t *testing.T, taskID, workerID string) *httptest.ResponseRecorder {
	t.Helper()
	tok, err := gwhandler.SignHS256Token(integrationJWTSecret, workerID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("SignHS256Token: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+taskID+"/reject", bytes.NewBufferString(`{"reason":"busy"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec
}

func (h *integrationHarness) getTaskViaHTTP(t *testing.T, taskID string) (status string, workerID string, count int32) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+taskID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/tasks/%s returned %d: %s", taskID, rec.Code, rec.Body.String())
	}
	var resp struct {
		Status            string `json:"status"`
		AssignedWorkerID  string `json:"assigned_worker_id"`
		ReassignmentCount int32  `json:"reassignment_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal GetTask: %v", err)
	}
	return resp.Status, resp.AssignedWorkerID, resp.ReassignmentCount
}

// Covers EC-TS-006: full cross-service seeded workflow (w3 -> w1 vs w5 geo tie-break -> w5 -> w8 -> Failed) + dead-end branch.
func TestEndToEnd_SmartTaskReassignment_SeededWorkflow(t *testing.T) {
	h := newIntegrationHarness(t)
	defer h.cleanupFunc()

	// Create Go task in "Moscow" (display name proves geo alias normalization end-to-end)
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/tasks",
		bytes.NewBufferString(`{"description":"Need a senior Go developer","client_id":"client-1","city":"Moscow"}`))
	createRec := httptest.NewRecorder()
	h.mux.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("CreateTask status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)
	taskID := created.TaskID

	// Attempt 0: w3 has highest seeded Go rating (4.75)
	h.pumpAllEvents(t)
	st, worker, cnt := h.getTaskViaHTTP(t, taskID)
	if st != "assigned" || worker != "w3" || cnt != 0 {
		t.Fatalf("attempt 0: got status=%s worker=%s count=%d, want assigned/w3/0", st, worker, cnt)
	}

	// Rejection #1 by w3 -> w1 (4.67, moscow) ties with w5 (4.67, ekaterinburg); geo batch picks w1!
	rec1 := h.rejectViaHTTP(t, taskID, "w3")
	if rec1.Code != http.StatusOK {
		t.Fatalf("rejection #1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, taskID)
	if st != "assigned" || worker != "w1" || cnt != 1 {
		t.Fatalf("reassignment #1: got status=%s worker=%s count=%d, want assigned/w1/1", st, worker, cnt)
	}
	if h.geoCounter.batchCalls != 1 {
		t.Fatalf("expected 1 GetDistancesBatch RPC for w1/w5 tie, got %d", h.geoCounter.batchCalls)
	}

	// Rejection #2 by w1 -> w5 (4.67, ekaterinburg)
	rec2 := h.rejectViaHTTP(t, taskID, "w1")
	if rec2.Code != http.StatusOK {
		t.Fatalf("rejection #2 failed: %d %s", rec2.Code, rec2.Body.String())
	}
	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, taskID)
	if st != "assigned" || worker != "w5" || cnt != 2 {
		t.Fatalf("reassignment #2: got status=%s worker=%s count=%d, want assigned/w5/2", st, worker, cnt)
	}

	// Rejection #3 by w5 -> w8 (4.50, empty city_id)
	rec3 := h.rejectViaHTTP(t, taskID, "w5")
	if rec3.Code != http.StatusOK {
		t.Fatalf("rejection #3 failed: %d %s", rec3.Code, rec3.Body.String())
	}
	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, taskID)
	if st != "assigned" || worker != "w8" || cnt != 3 {
		t.Fatalf("reassignment #3: got status=%s worker=%s count=%d, want assigned/w8/3", st, worker, cnt)
	}

	// Rejection #4 by w8 -> recursion limit exceeded -> status="failed", count stays 3
	rec4 := h.rejectViaHTTP(t, taskID, "w8")
	if rec4.Code != http.StatusOK {
		t.Fatalf("rejection #4 failed: %d %s", rec4.Code, rec4.Body.String())
	}
	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, taskID)
	if st != "failed" || worker != "" || cnt != 3 {
		t.Fatalf("after 4th rejection: got status=%s worker=%s count=%d, want failed//3", st, worker, cnt)
	}

	// SkillAnalyzer called ONLY ONCE across all 4 match cycles (cached immutable output)
	if h.saCounter.calls != 1 {
		t.Fatalf("SkillAnalyzer called %d times, want 1 (cached across retries)", h.saCounter.calls)
	}

	// Client received 3 task_reassigned notifications + 1 task_failed notification
	clientNotifs := h.notifRepo.ListByRecipient("client-1")
	reassignedCount := 0
	failedCount := 0
	for _, n := range clientNotifs {
		if n.TaskID != taskID {
			continue
		}
		switch n.Type {
		case notifdomain.NotificationTypeTaskReassigned:
			reassignedCount++
		case notifdomain.NotificationTypeTaskFailed:
			failedCount++
		}
	}
	if reassignedCount != 3 || failedCount != 1 {
		t.Fatalf("client-1 notifications: reassigned=%d failed=%d, want 3 and 1 (all=%+v)",
			reassignedCount, failedCount, clientNotifs)
	}

	// Dead-end on Reassignment #1: Rust has only 1 seeded worker (w9)
	rustCreate := httptest.NewRequest(http.MethodPost, "/api/v1/tasks",
		bytes.NewBufferString(`{"description":"Build Rust parser","client_id":"client-rust","city":"spb"}`))
	rustRec := httptest.NewRecorder()
	h.mux.ServeHTTP(rustRec, rustCreate)
	var rustCreated struct {
		TaskID string `json:"task_id"`
	}
	_ = json.Unmarshal(rustRec.Body.Bytes(), &rustCreated)

	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, rustCreated.TaskID)
	if st != "assigned" || worker != "w9" || cnt != 0 {
		t.Fatalf("rust initial match: got status=%s worker=%s count=%d, want assigned/w9/0", st, worker, cnt)
	}

	// w9 rejects -> 0 remaining Rust workers -> match.failed -> task.status="failed" + client notified!
	recRustRej := h.rejectViaHTTP(t, rustCreated.TaskID, "w9")
	if recRustRej.Code != http.StatusOK {
		t.Fatalf("rust rejection failed: %d", recRustRej.Code)
	}
	h.pumpAllEvents(t)
	st, worker, cnt = h.getTaskViaHTTP(t, rustCreated.TaskID)
	if st != "failed" || worker != "" || cnt != 1 {
		t.Fatalf("rust dead-end: got status=%s worker=%s count=%d, want failed//1", st, worker, cnt)
	}
	rustClientNotifs := h.notifRepo.ListByRecipient("client-rust")
	if len(rustClientNotifs) != 1 || rustClientNotifs[0].Type != notifdomain.NotificationTypeTaskFailed {
		t.Fatalf("expected 1 task_failed notification for client-rust, got %+v", rustClientNotifs)
	}
}
