package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/google/uuid"
)

func response(status int, value any) events.APIGatewayV2HTTPResponse {
	body, _ := json.Marshal(value)
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(body),
	}
}

func handle(_ context.Context, request events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	if request.RawPath == "/api/payinadmin/v1/admin-notify-test" {
		log.Print("admin-notify-test hit (no auth)")
		return response(200, map[string]any{"code": 0, "message": "success"})
	}
	claims := map[string]string{}
	if request.RequestContext.Authorizer != nil && request.RequestContext.Authorizer.JWT != nil {
		claims = request.RequestContext.Authorizer.JWT.Claims
	}
	requestID := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	return response(200, map[string]any{
		"echo": true, "component": os.Getenv("COMPONENT"),
		"routeKey": request.RequestContext.RouteKey, "rawPath": request.RawPath,
		"requestId": requestID, "claims": claims,
	})
}

func main() {
	lambda.Start(func(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return handle(ctx, request), nil
	})
}
