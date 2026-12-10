package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
)

//go:embed index.html
var indexHTML string

//go:embed app.html
var appHTML string

func response(status int, contentType, body string) events.APIGatewayV2HTTPResponse {
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status, Headers: map[string]string{"Content-Type": contentType}, Body: body,
	}
}

func handle(_ context.Context, request events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	switch request.RawPath {
	case "/demo", "/demo/", "/demo/index.html":
		return response(200, "text/html; charset=utf-8", indexHTML)
	case "/demo/app.html":
		return response(200, "text/html; charset=utf-8", appHTML)
	case "/demo/config.js":
		configuration, _ := json.Marshal(map[string]string{
			"tokenEndpoint": strings.TrimRight(os.Getenv("ISSUER_API_URL"), "/") + "/token",
			"apiUrl":        strings.TrimRight(os.Getenv("PROTECTED_API_URL"), "/"),
		})
		return response(200, "application/javascript; charset=utf-8", "window.SANDBOX = "+string(configuration)+";\n")
	default:
		body, _ := json.Marshal(map[string]string{"error": "not found", "path": request.RawPath})
		return response(404, "application/json", string(body))
	}
}

func main() {
	lambda.Start(func(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return handle(ctx, request), nil
	})
}
