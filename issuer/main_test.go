package main

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type fakeSSM struct {
	mu       sync.Mutex
	values   map[string]string
	calls    int
	failNext bool
}

func (f *fakeSSM) GetParameter(_ context.Context, input *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failNext {
		f.failNext = false
		return nil, errors.New("temporary SSM failure")
	}
	value, ok := f.values[*input.Name]
	if !ok {
		return nil, &types.ParameterNotFound{}
	}
	return &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value}}, nil
}

func testApplication(t *testing.T) (*application, *fakeSSM, *rsa.PrivateKey) {
	t.Helper()
	privateKey, privatePEM, err := rsakeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	jwks, _, err := rsakeys.JWKS(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	client := &fakeSSM{values: map[string]string{"/test/private-key": string(privatePEM), "/test/jwks": string(jwks)}}
	cache := &keyCache{load: func(ctx context.Context) (*ssmkeys.Material, error) {
		return ssmkeys.Load(ctx, client, "/test")
	}}
	return &application{cache: cache, now: func() time.Time { return time.Unix(1700000000, 0) }}, client, privateKey
}

func request(path string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{RawPath: path, RequestContext: events.APIGatewayV2HTTPRequestContext{DomainName: "issuer.example", HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{Method: "POST"}}}
}

func TestTokenAndCachedSigning(t *testing.T) {
	app, client, privateKey := testApplication(t)
	mint := app.handle(context.Background(), request("/token"))
	if mint.StatusCode != 200 {
		t.Fatalf("mint=%+v", mint)
	}
	var body struct {
		Token     string `json:"token"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err := json.Unmarshal([]byte(mint.Body), &body); err != nil || body.ExpiresIn != 900 {
		t.Fatalf("body=%s err=%v", mint.Body, err)
	}
	if err := rsakeys.Verify(body.Token, &privateKey.PublicKey); err != nil {
		t.Fatal(err)
	}
	if got := app.handle(context.Background(), request("/oidc/jwks.json")); got.StatusCode != 404 {
		t.Fatalf("jwks=%+v", got)
	}
	if got := app.handle(context.Background(), request("/oidc/.well-known/openid-configuration")); got.StatusCode != 404 {
		t.Fatalf("discovery=%+v", got)
	}
	_ = app.handle(context.Background(), request("/token"))
	if client.calls != 2 {
		t.Fatalf("SSM calls=%d, want one two-parameter load", client.calls)
	}
	if got := app.handle(context.Background(), request("/missing")); got.StatusCode != 404 {
		t.Fatalf("missing=%+v", got)
	}
}

func TestHandlerRejectsMismatchedPairWithoutCaching(t *testing.T) {
	app, client, _ := testApplication(t)
	other, _, err := rsakeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	otherJWKS, _, err := rsakeys.JWKS(&other.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	client.values["/test/jwks"] = string(otherJWKS)
	if got := app.handle(context.Background(), request("/token")); got.StatusCode != 500 {
		t.Fatalf("mismatched pair=%+v", got)
	}
	if app.cache.material != nil {
		t.Fatal("mismatched pair was cached")
	}
}

func TestFailureIsNotCachedAndInputRulesRemain(t *testing.T) {
	app, client, _ := testApplication(t)
	client.failNext = true
	if got := app.handle(context.Background(), request("/token")); got.StatusCode != 500 {
		t.Fatalf("first=%+v", got)
	}
	if got := app.handle(context.Background(), request("/token")); got.StatusCode != 200 {
		t.Fatalf("retry=%+v", got)
	}
	bad := request("/token")
	bad.Body = "{"
	if got := app.handle(context.Background(), bad); got.StatusCode != 400 {
		t.Fatalf("bad JSON=%+v", got)
	}
	short := request("/token")
	short.Body = `{"lifetime":1,"scope":"scp/payinadmin"}`
	if got := app.handle(context.Background(), short); got.StatusCode != 200 {
		t.Fatalf("clamp=%+v", got)
	}
	wrongScope := request("/token")
	wrongScope.Body = `{"scope":"other"}`
	if got := app.handle(context.Background(), wrongScope); got.StatusCode != 400 {
		t.Fatalf("scope=%+v", got)
	}
}
