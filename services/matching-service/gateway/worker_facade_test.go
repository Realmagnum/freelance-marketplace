package gateway

import (
	"context"
	"testing"

	workerfacadev1 "github.com/sskorolev/freelance-marketplace/gen/worker-facade/v1"
	"google.golang.org/grpc"
)

type fakeWorkerFacadeClient struct {
	lastReq *workerfacadev1.SearchBySkillsRequest
	resp    *workerfacadev1.SearchBySkillsResponse
}

func (f *fakeWorkerFacadeClient) GetWorker(context.Context, *workerfacadev1.GetWorkerRequest, ...grpc.CallOption) (*workerfacadev1.GetWorkerResponse, error) {
	return nil, nil
}

func (f *fakeWorkerFacadeClient) GetWorkersBatch(context.Context, *workerfacadev1.GetWorkersBatchRequest, ...grpc.CallOption) (*workerfacadev1.GetWorkersBatchResponse, error) {
	return nil, nil
}

func (f *fakeWorkerFacadeClient) SearchBySkills(_ context.Context, req *workerfacadev1.SearchBySkillsRequest, _ ...grpc.CallOption) (*workerfacadev1.SearchBySkillsResponse, error) {
	f.lastReq = req
	return f.resp, nil
}

func (f *fakeWorkerFacadeClient) GetWorkerWithRating(context.Context, *workerfacadev1.GetWorkerWithRatingRequest, ...grpc.CallOption) (*workerfacadev1.GetWorkerWithRatingResponse, error) {
	return nil, nil
}

func TestSearchBySkillsPreservesCityID(t *testing.T) {
	client := &fakeWorkerFacadeClient{
		resp: &workerfacadev1.SearchBySkillsResponse{
			Workers: []*workerfacadev1.Worker{
				{Id: "w1", Name: "Alice", Skills: []string{"go"}, CityId: "spb"},
				{Id: "w2", Name: "Bob", Skills: []string{"go"}, CityId: "msk"},
				{Id: "w3", Name: "NoCity", Skills: []string{"go"}},
			},
		},
	}
	gw := NewWorkerFacadeGateway(client)

	workers, err := gw.SearchBySkills(context.Background(), []string{"go"}, 10)
	if err != nil {
		t.Fatalf("SearchBySkills: %v", err)
	}
	if client.lastReq.GetLimit() != 10 || len(client.lastReq.GetSkills()) != 1 || client.lastReq.GetSkills()[0] != "go" {
		t.Fatalf("unexpected request: %+v", client.lastReq)
	}
	if len(workers) != 3 {
		t.Fatalf("workers = %d, want 3", len(workers))
	}
	if workers[0].CityID != "spb" || workers[1].CityID != "msk" || workers[2].CityID != "" {
		t.Fatalf("city ids not preserved: %+v", workers)
	}
	if workers[0].ID != "w1" || workers[0].Name != "Alice" || len(workers[0].Skills) != 1 {
		t.Fatalf("worker fields not mapped: %+v", workers[0])
	}
}
