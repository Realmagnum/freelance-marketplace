package main

import (
	"log"
	"net"
	"net/http"
	"os"

	gatewayv1 "github.com/sskorolev/freelance-marketplace/gen/api-gateway/v1"
	taskv1 "github.com/sskorolev/freelance-marketplace/gen/task/v1"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/gateway"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/handler"
	"github.com/sskorolev/freelance-marketplace/services/api-gateway/usecase"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"
)

const (
	defaultHTTPPort        = "8080"
	defaultGRPCPort        = "50051"
	defaultTaskServiceAddr = "localhost:50052"
)

func main() {
	httpPort := os.Getenv("HTTP_PORT")
	if httpPort == "" {
		httpPort = defaultHTTPPort
	}
	grpcPort := os.Getenv("PORT")
	if grpcPort == "" {
		grpcPort = defaultGRPCPort
	}
	taskAddr := os.Getenv("TASK_SERVICE_ADDR")
	if taskAddr == "" {
		taskAddr = defaultTaskServiceAddr
	}
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		log.Printf("WARNING: JWT_SECRET is not set; protected routes will fail closed with 401")
	}

	taskConn, err := grpc.NewClient(taskAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("failed to connect to task-service: %v", err)
	}
	defer taskConn.Close()

	taskGW := gateway.NewTaskGateway(taskv1.NewTaskServiceClient(taskConn))
	uc := usecase.NewGatewayUseCase(taskGW)
	verifier := handler.NewHMACTokenVerifier(jwtSecret)
	grpcHandler := handler.NewGatewayGRPCHandlerWithAuth(uc, verifier)
	httpHandler := handler.NewGatewayHTTPHandlerWithAuth(uc, verifier)

	go func() {
		lis, err := net.Listen("tcp", ":"+grpcPort)
		if err != nil {
			log.Fatalf("failed to listen on gRPC port %s: %v", grpcPort, err)
		}
		s := grpc.NewServer()
		gatewayv1.RegisterGatewayServiceServer(s, grpcHandler)
		reflection.Register(s)
		log.Printf("api-gateway gRPC server listening on :%s", grpcPort)
		if err := s.Serve(lis); err != nil {
			log.Fatalf("gRPC server failed: %v", err)
		}
	}()

	mux := handler.NewRouter(httpHandler)

	log.Printf("api-gateway HTTP server listening on :%s", httpPort)
	if err := http.ListenAndServe(":"+httpPort, mux); err != nil {
		log.Fatalf("HTTP server failed: %v", err)
	}
}
