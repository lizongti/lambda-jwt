package ssmkeys

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
)

type fakeClient struct {
	values map[string]string
	types  map[string]types.ParameterType
	puts   int
}

func (f *fakeClient) GetParameter(_ context.Context, input *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	value, ok := f.values[*input.Name]
	if !ok {
		return nil, &types.ParameterNotFound{}
	}
	if *input.Name == fakeNames().PrivateKey && (input.WithDecryption == nil || !*input.WithDecryption) {
		return nil, errors.New("private key was not decrypted")
	}
	return &ssm.GetParameterOutput{Parameter: &types.Parameter{Name: input.Name, Value: &value}}, nil
}

func (f *fakeClient) PutParameter(_ context.Context, input *ssm.PutParameterInput, _ ...func(*ssm.Options)) (*ssm.PutParameterOutput, error) {
	f.puts++
	if _, exists := f.values[*input.Name]; exists || (input.Overwrite != nil && *input.Overwrite) {
		return nil, errors.New("overwrite forbidden")
	}
	f.values[*input.Name] = *input.Value
	if f.types == nil {
		f.types = map[string]types.ParameterType{}
	}
	f.types[*input.Name] = input.Type
	return &ssm.PutParameterOutput{}, nil
}

func (f *fakeClient) DeleteParameter(_ context.Context, input *ssm.DeleteParameterInput, _ ...func(*ssm.Options)) (*ssm.DeleteParameterOutput, error) {
	delete(f.values, *input.Name)
	return &ssm.DeleteParameterOutput{}, nil
}

func fakeNames() Names {
	names, _ := ParameterNames("/test")
	return names
}

func TestEnsureCreatesThenReusesWithoutOverwrite(t *testing.T) {
	client := &fakeClient{values: map[string]string{}}
	material, status, err := Ensure(context.Background(), client, "/test")
	if err != nil || status != "created" || material.KeyID == "" {
		t.Fatalf("create: status=%s material=%v err=%v", status, material, err)
	}
	names := fakeNames()
	if client.types[names.PrivateKey] != types.ParameterTypeSecureString || client.types[names.JWKS] != types.ParameterTypeString {
		t.Fatalf("wrong parameter types: %v", client.types)
	}
	if client.puts != 2 {
		t.Fatalf("puts=%d", client.puts)
	}
	reused, status, err := Ensure(context.Background(), client, "/test")
	if err != nil || status != "reused" || reused.KeyID != material.KeyID || client.puts != 2 {
		t.Fatalf("reuse: status=%s err=%v puts=%d", status, err, client.puts)
	}
}

func TestEnsureRejectsIncompleteAndMismatchedParameters(t *testing.T) {
	names := fakeNames()
	privateKey, privatePEM, err := rsakeys.Generate()
	if err != nil {
		t.Fatal(err)
	}
	jwks, _, err := rsakeys.JWKS(&privateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	cases := []map[string]string{
		{names.PrivateKey: string(privatePEM)},
		{names.JWKS: string(jwks)},
		{names.PrivateKey: "invalid", names.JWKS: string(jwks)},
	}
	for _, values := range cases {
		client := &fakeClient{values: values}
		if _, _, err := Ensure(context.Background(), client, "/test"); err == nil {
			t.Fatalf("accepted invalid state: %v", values)
		}
		if client.puts != 0 {
			t.Fatal("invalid state modified parameters")
		}
	}

	other, _, _ := rsakeys.Generate()
	otherJWKS, _, _ := rsakeys.JWKS(&other.PublicKey)
	client := &fakeClient{values: map[string]string{names.PrivateKey: string(privatePEM), names.JWKS: string(otherJWKS)}}
	if _, _, err := Ensure(context.Background(), client, "/test"); err == nil || client.puts != 0 {
		t.Fatalf("mismatch accepted or modified: %v puts=%d", err, client.puts)
	}
}
