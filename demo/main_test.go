package main

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestPagesConfigAndNotFound(t *testing.T) {
	t.Setenv("ISSUER_API_URL", "https://a.example/")
	t.Setenv("PROTECTED_API_URL", "https://b.example/")
	for _, path := range []string{"/demo", "/demo/index.html", "/demo/app.html"} {
		got := handle(context.Background(), events.APIGatewayV2HTTPRequest{RawPath: path})
		if got.StatusCode != 200 || !strings.Contains(got.Headers["Content-Type"], "text/html") || !strings.Contains(got.Body, "<html") {
			t.Fatalf("%s=%+v", path, got)
		}
	}
	config := handle(context.Background(), events.APIGatewayV2HTTPRequest{RawPath: "/demo/config.js"})
	if config.StatusCode != 200 || !strings.Contains(config.Body, `"tokenEndpoint":"https://a.example/token"`) || !strings.Contains(config.Body, `"apiUrl":"https://b.example"`) {
		t.Fatalf("config=%+v", config)
	}
	missing := handle(context.Background(), events.APIGatewayV2HTTPRequest{RawPath: "/demo/missing"})
	if missing.StatusCode != 404 {
		t.Fatalf("missing=%+v", missing)
	}
}
