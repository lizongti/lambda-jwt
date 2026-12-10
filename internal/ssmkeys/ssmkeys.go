package ssmkeys

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
)

type Getter interface {
	GetParameter(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
}

type Client interface {
	Getter
	PutParameter(context.Context, *ssm.PutParameterInput, ...func(*ssm.Options)) (*ssm.PutParameterOutput, error)
	DeleteParameter(context.Context, *ssm.DeleteParameterInput, ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error)
}

type Material struct {
	PrivateKey *rsa.PrivateKey
	JWKS       []byte
	KeyID      string
}

type Names struct {
	PrivateKey string
	JWKS       string
}

func ParameterNames(prefix string) (Names, error) {
	prefix = strings.TrimRight(prefix, "/")
	if !strings.HasPrefix(prefix, "/") || len(prefix) < 2 {
		return Names{}, errors.New("SSM prefix must be an absolute parameter path")
	}
	return Names{PrivateKey: prefix + "/private-key", JWKS: prefix + "/jwks"}, nil
}

func get(ctx context.Context, client Getter, name string, decrypt bool) (string, error) {
	output, err := client.GetParameter(ctx, &ssm.GetParameterInput{Name: &name, WithDecryption: &decrypt})
	if err != nil {
		return "", err
	}
	if output.Parameter == nil || output.Parameter.Value == nil {
		return "", errors.New("SSM parameter has no value")
	}
	return *output.Parameter.Value, nil
}

func Load(ctx context.Context, client Getter, prefix string) (*Material, error) {
	names, err := ParameterNames(prefix)
	if err != nil {
		return nil, err
	}
	privatePEM, err := get(ctx, client, names.PrivateKey, true)
	if err != nil {
		return nil, fmt.Errorf("read private-key parameter: %w", err)
	}
	jwksText, err := get(ctx, client, names.JWKS, false)
	if err != nil {
		return nil, fmt.Errorf("read JWKS parameter: %w", err)
	}
	privateKey, err := rsakeys.ParsePrivateKey([]byte(privatePEM))
	if err != nil {
		return nil, fmt.Errorf("parse private-key parameter: %w", err)
	}
	kid, err := rsakeys.VerifyPair(privateKey, []byte(jwksText))
	if err != nil {
		return nil, fmt.Errorf("verify SSM key pair: %w", err)
	}
	return &Material{PrivateKey: privateKey, JWKS: []byte(jwksText), KeyID: kid}, nil
}

func LoadJWKS(ctx context.Context, client Getter, parameterName string) ([]byte, error) {
	text, err := get(ctx, client, parameterName, false)
	if err != nil {
		return nil, fmt.Errorf("read JWKS parameter: %w", err)
	}
	document := []byte(text)
	if _, _, err := rsakeys.PublicKey(document); err != nil {
		return nil, fmt.Errorf("parse JWKS parameter: %w", err)
	}
	return document, nil
}

func Ensure(ctx context.Context, client Client, prefix string) (*Material, string, error) {
	names, err := ParameterNames(prefix)
	if err != nil {
		return nil, "", err
	}
	_, privateErr := get(ctx, client, names.PrivateKey, true)
	_, publicErr := get(ctx, client, names.JWKS, false)
	privateMissing := isNotFound(privateErr)
	publicMissing := isNotFound(publicErr)
	if privateErr == nil && publicErr == nil {
		material, err := Load(ctx, client, prefix)
		return material, "reused", err
	}
	if !privateMissing || !publicMissing {
		return nil, "", fmt.Errorf("incomplete or unreadable SSM key pair: private=%v public=%v", errorStatus(privateErr), errorStatus(publicErr))
	}

	privateKey, privatePEM, err := rsakeys.Generate()
	if err != nil {
		return nil, "", err
	}
	jwks, kid, err := rsakeys.JWKS(&privateKey.PublicKey)
	if err != nil {
		return nil, "", err
	}
	if _, err := rsakeys.VerifyPair(privateKey, jwks); err != nil {
		return nil, "", err
	}
	overwrite := false
	if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: &names.PrivateKey, Value: stringPtr(string(privatePEM)), Type: types.ParameterTypeSecureString, Overwrite: &overwrite,
	}); err != nil {
		return nil, "", fmt.Errorf("create private-key parameter: %w", err)
	}
	if _, err := client.PutParameter(ctx, &ssm.PutParameterInput{
		Name: &names.JWKS, Value: stringPtr(string(jwks)), Type: types.ParameterTypeString, Overwrite: &overwrite,
	}); err != nil {
		_, _ = client.DeleteParameter(ctx, &ssm.DeleteParameterInput{Name: &names.PrivateKey})
		return nil, "", fmt.Errorf("create JWKS parameter: %w", err)
	}
	return &Material{PrivateKey: privateKey, JWKS: jwks, KeyID: kid}, "created", nil
}

func isNotFound(err error) bool {
	var target *types.ParameterNotFound
	return errors.As(err, &target)
}

func errorStatus(err error) string {
	if err == nil {
		return "present"
	}
	if isNotFound(err) {
		return "missing"
	}
	return "unreadable"
}

func stringPtr(value string) *string { return &value }
