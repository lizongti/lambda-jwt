package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type jwksLoader func(context.Context) ([]byte, error)

type jwksCache struct {
	mu       sync.Mutex
	document []byte
	load     jwksLoader
}

func (c *jwksCache) get(ctx context.Context) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.document != nil {
		return c.document, nil
	}
	document, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	c.document = document
	return document, nil
}

type application struct {
	cache *jwksCache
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
	case "/oidc/.well-known/openid-configuration":
		return jsonResponse(200, map[string]any{
			"issuer":                                issuer,
			"jwks_uri":                              issuer + "/jwks.json",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	case "/oidc/jwks.json":
		document, err := a.cache.get(ctx)
		if err != nil {
			log.Printf("load SSM JWKS: %v", err)
			return jsonResponse(500, map[string]string{"error": "JWKS unavailable"})
		}
		return response(200, "application/json", string(document))
	default:
		return jsonResponse(404, map[string]string{"error": "not found", "path": request.RawPath})
	}
}

func newApplication(ctx context.Context) (*application, error) {
	parameterName := strings.TrimSpace(os.Getenv("SSM_JWKS_PARAMETER"))
	if !strings.HasPrefix(parameterName, "/") || !strings.HasSuffix(parameterName, "/jwks") {
		return nil, errors.New("invalid SSM JWKS parameter environment")
	}
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	client := ssm.NewFromConfig(cfg)
	cache := &jwksCache{load: func(ctx context.Context) ([]byte, error) {
		return ssmkeys.LoadJWKS(ctx, client, parameterName)
	}}
	return &application{cache: cache}, nil
}

func main() {
	app, err := newApplication(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	lambda.Start(func(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return app.handle(ctx, request), nil
	})
}
