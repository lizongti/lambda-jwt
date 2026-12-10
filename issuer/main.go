package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/google/uuid"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type keyLoader func(context.Context) (*ssmkeys.Material, error)

type keyCache struct {
	mu       sync.Mutex
	material *ssmkeys.Material
	load     keyLoader
}

func (c *keyCache) get(ctx context.Context) (*ssmkeys.Material, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.material != nil {
		return c.material, nil
	}
	material, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	c.material = material
	return material, nil
}

type application struct {
	cache *keyCache
	now   func() time.Time
}

type tokenRequest struct {
	Scope    string `json:"scope"`
	Account  string `json:"account"`
	Lifetime int    `json:"lifetime"`
}

func response(status int, contentType, body string) events.APIGatewayV2HTTPResponse {
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": contentType},
		Body:       body,
	}
}

func jsonResponse(status int, value any) events.APIGatewayV2HTTPResponse {
	body, err := json.Marshal(value)
	if err != nil {
		return response(500, "application/json", `{"error":"response encoding failed"}`)
	}
	return response(status, "application/json", string(body))
}

func (a *application) handle(ctx context.Context, request events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	issuer := "https://" + request.RequestContext.DomainName + "/oidc"
	switch request.RawPath {
	case "/token":
		return a.mintToken(ctx, request, issuer)
	default:
		return jsonResponse(404, map[string]string{"error": "not found", "path": request.RawPath})
	}
}

func (a *application) mintToken(ctx context.Context, request events.APIGatewayV2HTTPRequest, issuer string) events.APIGatewayV2HTTPResponse {
	input := tokenRequest{Scope: "scp/payinadmin", Account: "sandbox_operator", Lifetime: 900}
	if request.RequestContext.HTTP.Method == "GET" {
		input.Scope = valueOr(request.QueryStringParameters["scope"], input.Scope)
		input.Account = valueOr(request.QueryStringParameters["account"], input.Account)
		if raw := request.QueryStringParameters["lifetime"]; raw != "" {
			lifetime, err := strconv.Atoi(raw)
			if err != nil {
				return jsonResponse(400, map[string]string{"error": "lifetime must be an integer"})
			}
			input.Lifetime = lifetime
		}
	} else if request.Body != "" {
		if err := json.Unmarshal([]byte(request.Body), &input); err != nil {
			return jsonResponse(400, map[string]string{"error": "invalid JSON body"})
		}
	}
	if !strings.HasPrefix(input.Scope, "scp/") {
		return jsonResponse(400, map[string]string{"error": "scope must be scp/<component>"})
	}
	input.Lifetime = min(max(input.Lifetime, 60), 900)
	material, err := a.cache.get(ctx)
	if err != nil {
		log.Printf("load SSM key pair for token: %v", err)
		return jsonResponse(500, map[string]string{"error": "key pair unavailable"})
	}
	now := a.now().Unix()
	claims := rsakeys.Claims{
		Issuer: issuer, Audience: "scp-admin", Subject: "sandbox-user-sk",
		Account: input.Account, Scope: input.Scope, IssuedAt: now - 30,
		NotBefore: now - 30, ExpiresAt: now + int64(input.Lifetime), JWTID: uuid.NewString(),
	}
	token, err := rsakeys.Mint(material.PrivateKey, material.KeyID, claims)
	if err != nil {
		log.Printf("sign token: %v", err)
		return jsonResponse(500, map[string]string{"error": "token signing failed"})
	}
	return jsonResponse(200, map[string]any{
		"token": token, "tokenType": "Bearer", "expiresIn": input.Lifetime,
		"expiresAt": claims.ExpiresAt, "scope": input.Scope, "account": input.Account,
	})
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func newApplication(ctx context.Context) (*application, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	client := ssm.NewFromConfig(cfg)
	privateName := getenv("SSM_PRIVATE_KEY_PARAMETER")
	jwksName := getenv("SSM_JWKS_PARAMETER")
	if privateName == "" || jwksName == "" || !strings.HasSuffix(privateName, "/private-key") || !strings.HasSuffix(jwksName, "/jwks") {
		return nil, errors.New("invalid SSM parameter environment")
	}
	prefix := strings.TrimSuffix(privateName, "/private-key")
	if prefix+"/jwks" != jwksName {
		return nil, errors.New("SSM parameter names must share one prefix")
	}
	cache := &keyCache{load: func(ctx context.Context) (*ssmkeys.Material, error) {
		return ssmkeys.Load(ctx, client, prefix)
	}}
	return &application{cache: cache, now: time.Now}, nil
}

func main() {
	ctx := context.Background()
	app, err := newApplication(ctx)
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(func(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return app.handle(ctx, request), nil
	})
}

var getenv = func(key string) string { return strings.TrimSpace(getenvOS(key)) }
