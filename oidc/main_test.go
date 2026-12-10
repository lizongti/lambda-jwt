package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type fakeSSM struct {
	mu       sync.Mutex
	value    string
	calls    int
	failNext bool
}

func (f *fakeSSM) GetParameter(_ context.Context, _ *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failNext {
		f.failNext = false
		return nil, errors.New("temporary SSM failure")
	}
	if f.value == "" {
		return nil, &types.ParameterNotFound{}
	}
	return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &f.value}}, nil
}

func testApplication(t *testing.T) (*application, *fakeSSM, string) {
	t.Helper()
	privateKey, _, err := rsakeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	document, _, err := rsakeys.JWKS(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	client := &fakeSSM{value: string(document)}
	cache := &jwksCache{load: func(ctx context.Context) ([]byte, error) {
		return ssmkeys.LoadJWKS(ctx, client, "/test/jwks")
	}}
	return &application{cache: cache}, client, string(document)
}

func request(path string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{RawPath: path, RequestContext: events.APIGatewayV2HTTPRequestContext{DomainName: "issuer.example"}}
}

func TestRoutesAndCachedJWKS(t *testing.T) {
	app, client, document := testApplication(t)
	discovery := app.handle(context.Background(), request("/oidc/.well-known/openid-configuration"))
	if discovery.StatusCode != 200 || client.calls != 0 {
		t.Fatalf("discovery=%+v calls=%d", discovery, client.calls)
	}
	var discoveryBody struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if err := json.Unmarshal([]byte(discovery.Body), &discoveryBody); err != nil {
		t.Fatal(err)
	}
	if discoveryBody.Issuer != "https://issuer.example/oidc" || discoveryBody.JWKSURI != "https://issuer.example/oidc/jwks.json" {
		t.Fatalf("discovery body=%s", discovery.Body)
	}
	for range 2 {
		got := app.handle(context.Background(), request("/oidc/jwks.json"))
		if got.StatusCode != 200 || got.Body != document {
			t.Fatalf("jwks=%+v", got)
		}
	}
	if client.calls != 1 {
		t.Fatalf("SSM calls=%d, want one cached load", client.calls)
	}
	if got := app.handle(context.Background(), request("/token")); got.StatusCode != 404 {
		t.Fatalf("token=%+v", got)
	}
}

func TestFailureIsNotCached(t *testing.T) {
	app, client, _ := testApplication(t)
	client.failNext = true
	if got := app.handle(context.Background(), request("/oidc/jwks.json")); got.StatusCode != 500 {
		t.Fatalf("first=%+v", got)
	}
	if app.cache.document != nil {
		t.Fatal("failed load was cached")
	}
	if got := app.handle(context.Background(), request("/oidc/jwks.json")); got.StatusCode != 200 {
		t.Fatalf("retry=%+v", got)
	}
}

func TestInvalidJWKSIsNotCached(t *testing.T) {
	app, client, _ := testApplication(t)
	client.value = `{"keys":[]}`
	if got := app.handle(context.Background(), request("/oidc/jwks.json")); got.StatusCode != 500 {
		t.Fatalf("invalid JWKS=%+v", got)
	}
	if app.cache.document != nil {
		t.Fatal("invalid JWKS was cached")
	}
}
