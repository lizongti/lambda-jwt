package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestPublicCallbackAndClaimsEcho(t *testing.T) {
	t.Setenv("COMPONENT", "payinadmin")
	public := handle(context.Background(), events.APIGatewayV2HTTPRequest{RawPath: "/api/payinadmin/v1/admin-notify-test"})
	if public.StatusCode != 200 || !strings.Contains(public.Body, `"success"`) {
		t.Fatalf("public=%+v", public)
	}
	request := events.APIGatewayV2HTTPRequest{RawPath: "/v1/items", RequestContext: events.APIGatewayV2HTTPRequestContext{RouteKey: "$default", Authorizer: &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{JWT: &events.APIGatewayV2HTTPRequestContextAuthorizerJWTDescription{Claims: map[string]string{"sub": "sandbox-user-sk", "scope": "scp/payinadmin"}}}}}
	got := handle(context.Background(), request)
	var body map[string]any
	if err := json.Unmarshal([]byte(got.Body), &body); err != nil {
		t.Fatal(err)
	}
	claims := body["claims"].(map[string]any)
	if got.StatusCode != 200 || body["component"] != "payinadmin" || body["rawPath"] != "/v1/items" || claims["sub"] != "sandbox-user-sk" {
		t.Fatalf("echo=%s", got.Body)
	}
}
