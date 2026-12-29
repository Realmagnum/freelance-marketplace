package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	geov1 "github.com/sskorolev/freelance-marketplace/gen/geo/v1"
	georepo "github.com/sskorolev/freelance-marketplace/services/geo-service/repository"
	geouc "github.com/sskorolev/freelance-marketplace/services/geo-service/usecase"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/domain"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/gateway"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/repository"
	"github.com/sskorolev/freelance-marketplace/services/matching-service/usecase"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type spySkillAnalyzer struct {
	calls  int
	result domain.AnalysisResult
	err    error
}

func (s *spySkillAnalyzer) AnalyzeText(_ context.Context, _ string) (domain.AnalysisResult, error) {
	s.calls++
	if s.err != nil {
		return domain.AnalysisResult{}, s.err
	}
	return s.result, nil
}

type stubWorkerSearcher struct {
	workers []domain.WorkerInfo
	err     error
	calls   int
}

func (s *stubWorkerSearcher) SearchBySkills(_ context.Context, _ []string, _ int) ([]domain.WorkerInfo, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return s.workers, nil
}

type stubRatingProvider struct {
	ratings map[string]float64
	err     error
}

func (s *stubRatingProvider) GetAverageRating(_ context.Context, workerID string) (float64, error) {
	if s.err != nil {
		return 0, s.err
	}
	return s.ratings[workerID], nil
}

type spyGeoClient struct {
	geov1.GeoServiceClient
	uc         *geouc.GeoUseCase
	batchCalls int
	singleCall int
	failErr    error
}

func (s *spyGeoClient) GetDistance(_ context.Context, _ *geov1.GetDistanceRequest, _ ...grpc.CallOption) (*geov1.GetDistanceResponse, error) {
	s.singleCall++
	return nil, status.Error(codes.Unimplemented, "must use GetDistancesBatch")
}

func (s *spyGeoClient) GetDistancesBatch(_ context.Context, in *geov1.GetDistancesBatchRequest, _ ...grpc.CallOption) (*geov1.GetDistancesBatchResponse, error) {
	s.batchCalls++
	if s.failErr != nil {
		return nil, s.failErr
	}
	pairs := make([]struct{ FromID, ToID string }, 0, len(in.GetPairs()))
	_ = pairs
	geoRepo := georepo.NewMemoryRepo()
	geoUC := s.uc
	if geoUC == nil {
		geoUC = geouc.NewGeoUseCase(geoRepo)
	}
	dists := make([]float64, 0, len(in.GetPairs()))
	for _, p := range in.GetPairs() {
		d, err := geoUC.GetDistance(p.GetCityFrom(), p.GetCityTo())
		if err != nil {
			return nil, status.Error(codes.NotFound, err.Error())
		}
		dists = append(dists, d)
	}
	return &geov1.GetDistancesBatchResponse{Distances: dists}, nil
}

func drainMatchOutbox(repo *repository.MemoryMatchRepository) []domain.OutboxEvent {
	evts := repo.PollEvents()
	for _, e := range evts {
		repo.MarkPublished(e.ID)
	}
	return evts
}

// Covers EC-MS-001: identical ratings broken by physical distance via ONE GetDistancesBatch RPC (zero GetDistance calls).
func TestGeoDistanceTieBreaker_SingleBatchRPC(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
	searcher := &stubWorkerSearcher{
		workers: []domain.WorkerInfo{
			{ID: "w5", Name: "Ekb Worker", Skills: []string{"Go"}, CityID: "ekaterinburg"},
			{ID: "w2", Name: "Spb Worker", Skills: []string{"Go"}, CityID: "spb"},
			{ID: "w1", Name: "Moscow Worker", Skills: []string{"Go"}, CityID: "moscow"},
		},
	}
	ratings := &stubRatingProvider{
		ratings: map[string]float64{"w1": 4.67, "w2": 4.67, "w5": 4.67},
	}
	geoSpy := &spyGeoClient{}
	geoGW := gateway.NewGeoGateway(geoSpy)

	uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, geoGW)
	uc.ProcessTaskCreated(domain.TaskCreatedEvent{
		TaskID:      "task-tie",
		ClientID:    "client-1",
		Description: "Need Go dev",
		City:        "moscow",
	})

	if geoSpy.singleCall != 0 {
		t.Fatalf("expected 0 single GetDistance RPCs, got %d", geoSpy.singleCall)
	}
	if geoSpy.batchCalls != 1 {
		t.Fatalf("expected exactly 1 GetDistancesBatch RPC, got %d", geoSpy.batchCalls)
	}

	evts := drainMatchOutbox(repo)
	if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFound {
		t.Fatalf("expected 1 match.found event, got %+v", evts)
	}
	var payload struct {
		MatchID  string `json:"match_id"`
		WorkerID string `json:"worker_id"`
	}
	if err := json.Unmarshal(evts[0].Payload, &payload); err != nil {
		t.Fatalf("unmarshal match.found: %v", err)
	}
	if payload.WorkerID != "w1" {
		t.Fatalf("expected closest tied worker w1 (moscow), got %s", payload.WorkerID)
	}

	res, err := uc.GetMatchResult(payload.MatchID)
	if err != nil {
		t.Fatalf("GetMatchResult: %v", err)
	}
	// Order must be moscow (0 km) -> spb (~634 km) -> ekaterinburg (~1417 km)
	if res.Candidates[0].WorkerID != "w1" || res.Candidates[1].WorkerID != "w2" || res.Candidates[2].WorkerID != "w5" {
		t.Fatalf("unexpected candidate distance ranking: %+v", res.Candidates)
	}
}

// Covers EC-MS-002: unknown city / empty CityID / geo outage NEVER defaults to 0 km.
func TestUnknownCityFallback_NeverZeroKm(t *testing.T) {
	t.Run("partial unknown city loses to known city", func(t *testing.T) {
		repo := repository.NewMemoryMatchRepository()
		analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
		searcher := &stubWorkerSearcher{
			workers: []domain.WorkerInfo{
				{ID: "w0-empty", Name: "No City", Skills: []string{"Go"}, CityID: ""},
				{ID: "w0-unknown", Name: "Unknown City", Skills: []string{"Go"}, CityID: "krasnodar"},
				{ID: "w5-ekb", Name: "Ekb Worker", Skills: []string{"Go"}, CityID: "ekaterinburg"},
			},
		}
		ratings := &stubRatingProvider{
			ratings: map[string]float64{"w0-empty": 4.5, "w0-unknown": 4.5, "w5-ekb": 4.5},
		}
		geoSpy := &spyGeoClient{}
		uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, gateway.NewGeoGateway(geoSpy))

		uc.ProcessTaskCreated(domain.TaskCreatedEvent{
			TaskID:      "task-unk",
			ClientID:    "client-1",
			Description: "Need Go dev",
			City:        "moscow",
		})

		evts := drainMatchOutbox(repo)
		if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFound {
			t.Fatalf("expected 1 match.found, got %+v", evts)
		}
		var payload struct {
			MatchID  string `json:"match_id"`
			WorkerID string `json:"worker_id"`
		}
		_ = json.Unmarshal(evts[0].Payload, &payload)
		if payload.WorkerID != "w5-ekb" {
			t.Fatalf("known city w5-ekb must beat unknown/empty cities (never 0 km), got %s", payload.WorkerID)
		}

		res, _ := uc.GetMatchResult(payload.MatchID)
		if !res.Candidates[0].DistanceKnown || res.Candidates[0].DistanceKm <= 0 {
			t.Errorf("expected w5-ekb DistanceKnown=true >0 km, got %+v", res.Candidates[0])
		}
		if res.Candidates[1].DistanceKnown || res.Candidates[2].DistanceKnown {
			t.Errorf("expected unknown cities DistanceKnown=false, got %+v", res.Candidates)
		}
	})

	t.Run("geo outage falls back deterministically without 0 km", func(t *testing.T) {
		repo := repository.NewMemoryMatchRepository()
		analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
		searcher := &stubWorkerSearcher{
			workers: []domain.WorkerInfo{
				{ID: "w5", Name: "Worker 5", Skills: []string{"Go"}, CityID: "ekaterinburg"},
				{ID: "w1", Name: "Worker 1", Skills: []string{"Go"}, CityID: "moscow"},
			},
		}
		ratings := &stubRatingProvider{ratings: map[string]float64{"w1": 4.5, "w5": 4.5}}
		geoSpy := &spyGeoClient{failErr: status.Error(codes.Unavailable, "geo down")}
		uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, gateway.NewGeoGateway(geoSpy))

		uc.ProcessTaskCreated(domain.TaskCreatedEvent{TaskID: "task-outage", Description: "Go", City: "moscow"})
		evts := drainMatchOutbox(repo)
		if len(evts) != 1 {
			t.Fatalf("expected 1 match.found, got %d", len(evts))
		}
		var payload struct {
			MatchID string `json:"match_id"`
		}
		_ = json.Unmarshal(evts[0].Payload, &payload)
		res, _ := uc.GetMatchResult(payload.MatchID)
		for _, c := range res.Candidates {
			if c.DistanceKnown {
				t.Errorf("expected DistanceKnown=false on geo outage, got %+v", c)
			}
		}
	})
}

// Covers EC-MS-003 & EC-MS-004: cached SkillAnalyzer output reused across reassignments, rejected workers excluded.
func TestSkillAnalyzerCachedAndExclusionsEnforced(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
	searcher := &stubWorkerSearcher{
		workers: []domain.WorkerInfo{
			{ID: "w3", Name: "W3", Skills: []string{"Go"}, CityID: "novosibirsk"},
			{ID: "w1", Name: "W1", Skills: []string{"Go"}, CityID: "moscow"},
			{ID: "w5", Name: "W5", Skills: []string{"Go"}, CityID: "ekaterinburg"},
			{ID: "w8", Name: "W8", Skills: []string{"Go"}, CityID: ""},
		},
	}
	ratings := &stubRatingProvider{
		ratings: map[string]float64{"w3": 4.75, "w1": 4.67, "w5": 4.67, "w8": 4.50},
	}
	geoGW := gateway.NewGeoGateway(&spyGeoClient{})
	uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, geoGW)

	// Attempt 0
	uc.ProcessTaskCreated(domain.TaskCreatedEvent{
		TaskID: "task-1", ClientID: "client-1", Description: "Need Go", City: "moscow",
	})
	evts := drainMatchOutbox(repo)
	if len(evts) != 1 {
		t.Fatalf("attempt 0: expected 1 event")
	}

	// Reassignments 1, 2, 3
	reassignments := []struct {
		attempt  int32
		prev     string
		rejected []string
		wantNext string
	}{
		{1, "w3", []string{"w3"}, "w1"},
		{2, "w1", []string{"w3", "w1"}, "w5"},
		{3, "w5", []string{"w3", "w1", "w5"}, "w8"},
	}
	for _, r := range reassignments {
		uc.ProcessOfferRejected(domain.OfferRejectedEvent{
			TaskID:            "task-1",
			ClientID:          "client-1",
			Description:       "Need Go",
			City:              "moscow",
			RejectedWorkerID:  r.prev,
			RejectedWorkerIDs: r.rejected,
			ReassignmentCount: r.attempt,
		})
		evts = drainMatchOutbox(repo)
		if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFound {
			t.Fatalf("attempt %d: expected match.found, got %+v", r.attempt, evts)
		}
		var payload struct {
			WorkerID         string `json:"worker_id"`
			ClientID         string `json:"client_id"`
			Attempt          int32  `json:"attempt"`
			IsReassignment   bool   `json:"is_reassignment"`
			PreviousWorkerID string `json:"previous_worker_id"`
		}
		_ = json.Unmarshal(evts[0].Payload, &payload)
		if payload.WorkerID != r.wantNext || payload.Attempt != r.attempt || !payload.IsReassignment ||
			payload.PreviousWorkerID != r.prev || payload.ClientID != "client-1" {
			t.Fatalf("attempt %d: unexpected match.found payload: %+v", r.attempt, payload)
		}
	}

	if analyzer.calls != 1 {
		t.Fatalf("SkillAnalyzer.AnalyzeText called %d times across 4 attempts, want exactly 1 (cached)", analyzer.calls)
	}
}

// Covers EC-MS-005: zero remaining eligible candidates on attempt 0 or reassignment 1 emits match.failed via outbox.
func TestZeroEligibleCandidates_EmitsMatchFailed(t *testing.T) {
	t.Run("attempt 0 zero candidates", func(t *testing.T) {
		repo := repository.NewMemoryMatchRepository()
		analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
		searcher := &stubWorkerSearcher{workers: nil}
		ratings := &stubRatingProvider{}
		uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, nil)

		uc.ProcessTaskCreated(domain.TaskCreatedEvent{TaskID: "task-empty", ClientID: "c1", Description: "Go", City: "moscow"})
		evts := drainMatchOutbox(repo)
		if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFailed {
			t.Fatalf("expected 1 match.failed event, got %+v", evts)
		}
	})

	t.Run("reassignment 1 all candidates excluded", func(t *testing.T) {
		repo := repository.NewMemoryMatchRepository()
		analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"rust"}}}
		searcher := &stubWorkerSearcher{
			workers: []domain.WorkerInfo{{ID: "w9", Name: "Rust Dev", Skills: []string{"Rust"}}},
		}
		ratings := &stubRatingProvider{ratings: map[string]float64{"w9": 3.33}}
		uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, nil)

		uc.ProcessOfferRejected(domain.OfferRejectedEvent{
			TaskID:            "task-rust",
			ClientID:          "c2",
			Description:       "Rust",
			City:              "moscow",
			RejectedWorkerID:  "w9",
			RejectedWorkerIDs: []string{"w9"},
			ReassignmentCount: 1,
		})
		evts := drainMatchOutbox(repo)
		if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFailed {
			t.Fatalf("expected 1 match.failed event, got %+v", evts)
		}
		var payload struct {
			Reason  string `json:"reason"`
			Attempt int32  `json:"attempt"`
		}
		_ = json.Unmarshal(evts[0].Payload, &payload)
		if payload.Reason != domain.FailureReasonNoEligibleCandidates || payload.Attempt != 1 {
			t.Fatalf("unexpected match.failed payload: %+v", payload)
		}
	})
}

// Covers EC-MS-006: transient downstream error keeps attempt pending (retryable); completed attempt deduplicates replay.
func TestTransientRPCFailureRetryable_AndCompletedDedup(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
	searcher := &stubWorkerSearcher{
		workers: []domain.WorkerInfo{{ID: "w1", Name: "W1", Skills: []string{"Go"}, CityID: "moscow"}},
		err:     errors.New("temporary network glitch"),
	}
	ratings := &stubRatingProvider{ratings: map[string]float64{"w1": 4.67}}
	uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, nil)

	ev := domain.OfferRejectedEvent{
		TaskID:            "task-retry",
		ClientID:          "c1",
		Description:       "Go",
		City:              "moscow",
		RejectedWorkerID:  "w3",
		RejectedWorkerIDs: []string{"w3"},
		ReassignmentCount: 1,
	}

	// First delivery suffers transient error -> stays pending, 0 outbox events
	uc.ProcessOfferRejected(ev)
	if evts := drainMatchOutbox(repo); len(evts) != 0 {
		t.Fatalf("expected 0 outbox events on transient error, got %d", len(evts))
	}

	// Second delivery after downstream recovers -> completes and emits match.found
	searcher.err = nil
	uc.ProcessOfferRejected(ev)
	evts := drainMatchOutbox(repo)
	if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFound {
		t.Fatalf("expected retry to emit 1 match.found, got %+v", evts)
	}

	// Third duplicate replay -> deduplicated (0 new outbox events)
	uc.ProcessOfferRejected(ev)
	if extra := drainMatchOutbox(repo); len(extra) != 0 {
		t.Fatalf("expected duplicate replay to be ignored, got %d events", len(extra))
	}
}

// Covers EC-MS-007: defense-in-depth blocks reassignment_count > 3 without invoking downstream RPCs.
func TestDefenseInDepth_ExceedingMaxReassignments(t *testing.T) {
	repo := repository.NewMemoryMatchRepository()
	analyzer := &spySkillAnalyzer{result: domain.AnalysisResult{Requirements: []string{"go"}}}
	searcher := &stubWorkerSearcher{}
	ratings := &stubRatingProvider{}
	uc := usecase.NewMatchingUseCase(repo, analyzer, searcher, ratings, nil)

	uc.ProcessOfferRejected(domain.OfferRejectedEvent{
		TaskID:            "task-over",
		ClientID:          "c1",
		Description:       "Go",
		ReassignmentCount: 4,
	})

	if analyzer.calls != 0 || searcher.calls != 0 {
		t.Fatalf("expected 0 downstream RPCs when attempt > 3, got analyzer=%d searcher=%d", analyzer.calls, searcher.calls)
	}
	evts := drainMatchOutbox(repo)
	if len(evts) != 1 || evts[0].Subject != usecase.NATSSubjectMatchFailed {
		t.Fatalf("expected 1 match.failed event, got %+v", evts)
	}
	var payload struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(evts[0].Payload, &payload)
	if payload.Reason != domain.FailureReasonMaxReassignments {
		t.Fatalf("expected reason=%q, got %q", domain.FailureReasonMaxReassignments, payload.Reason)
	}
}
