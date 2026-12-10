package rsakeys

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestGenerateJWKSAndMint(t *testing.T) {
	_, privatePEM, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParsePrivateKey(privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	jwks, kid, err := JWKS(&parsed.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	_, repeatedKid, err := JWKS(&parsed.PublicKey)
	if err != nil || repeatedKid != kid {
		t.Fatalf("unstable kid: %q %q %v", kid, repeatedKid, err)
	}
	jwk, err := ParseDocument(jwks)
	if err != nil {
		t.Fatal(err)
	}
	if jwk.Kty != "RSA" || jwk.Alg != "RS256" || jwk.Use != "sig" || jwk.Kid != kid || jwk.N == "" || jwk.E != "AQAB" {
		t.Fatalf("unexpected JWK: %+v", jwk)
	}
	verifiedKid, err := VerifyPair(parsed, jwks)
	if err != nil || verifiedKid != kid {
		t.Fatalf("pair verification: %q %v", verifiedKid, err)
	}
	claims := Claims{Issuer: "issuer", Audience: "scp-admin", Subject: "subject", Account: "account", Scope: "scp/payinadmin", IssuedAt: 1, NotBefore: 1, ExpiresAt: 61, JWTID: "id"}
	token, err := Mint(parsed, kid, claims)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(token, &parsed.PublicKey); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	headerBytes, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var header map[string]string
	_ = json.Unmarshal(headerBytes, &header)
	if header["alg"] != "RS256" || header["typ"] != "JWT" || header["kid"] != kid {
		t.Fatalf("unexpected header: %v", header)
	}
	tampered := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"attacker"}`)) + "." + parts[2]
	if err := Verify(tampered, &parsed.PublicKey); err == nil {
		t.Fatal("tampered token verified")
	}
}

func TestRejectsInvalidKeysAndMismatchedPair(t *testing.T) {
	if _, err := ParsePrivateKey([]byte("not PEM")); err == nil {
		t.Fatal("invalid PEM accepted")
	}
	first, _, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	jwks, _, err := JWKS(&second.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyPair(first, jwks); err == nil {
		t.Fatal("mismatched pair accepted")
	}
	jwks[0] = '['
	if _, _, err := PublicKey(jwks); err == nil {
		t.Fatal("invalid JWKS accepted")
	}
}
