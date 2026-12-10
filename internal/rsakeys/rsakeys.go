package rsakeys

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

var b64u = base64.RawURLEncoding

type JWK struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type Document struct {
	Keys []JWK `json:"keys"`
}

type Claims struct {
	Issuer    string `json:"iss"`
	Audience  string `json:"aud"`
	Subject   string `json:"sub"`
	Account   string `json:"account"`
	Scope     string `json:"scope"`
	IssuedAt  int64  `json:"iat"`
	NotBefore int64  `json:"nbf"`
	ExpiresAt int64  `json:"exp"`
	JWTID     string `json:"jti"`
}

func Generate() (*rsa.PrivateKey, []byte, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func ParsePrivateKey(data []byte) (*rsa.PrivateKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return nil, errors.New("expected one PKCS#8 PRIVATE KEY PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok || key.N.BitLen() != 2048 {
		return nil, errors.New("expected an RSA 2048 private key")
	}
	return key, key.Validate()
}

func JWKS(publicKey *rsa.PublicKey) ([]byte, string, error) {
	if publicKey == nil || publicKey.N == nil || publicKey.N.Sign() <= 0 || publicKey.E < 2 {
		return nil, "", errors.New("invalid RSA public key")
	}
	n := b64u.EncodeToString(publicKey.N.Bytes())
	e := b64u.EncodeToString(big.NewInt(int64(publicKey.E)).Bytes())
	thumbprint := sha256.Sum256([]byte(fmt.Sprintf(`{"e":%q,"kty":"RSA","n":%q}`, e, n)))
	kid := b64u.EncodeToString(thumbprint[:])
	document, err := json.Marshal(Document{Keys: []JWK{{
		Kty: "RSA", Kid: kid, Use: "sig", Alg: "RS256", N: n, E: e,
	}}})
	return document, kid, err
}

func ParseDocument(data []byte) (JWK, error) {
	var document Document
	if err := json.Unmarshal(data, &document); err != nil {
		return JWK{}, err
	}
	if len(document.Keys) != 1 {
		return JWK{}, errors.New("JWKS must contain exactly one key")
	}
	key := document.Keys[0]
	if key.Kty != "RSA" || key.Alg != "RS256" || key.Use != "sig" || key.Kid == "" || key.N == "" || key.E == "" {
		return JWK{}, errors.New("invalid RSA signing JWK")
	}
	return key, nil
}

func PublicKey(data []byte) (*rsa.PublicKey, string, error) {
	jwk, err := ParseDocument(data)
	if err != nil {
		return nil, "", err
	}
	modulus, err := b64u.DecodeString(jwk.N)
	if err != nil {
		return nil, "", err
	}
	exponent, err := b64u.DecodeString(jwk.E)
	if err != nil {
		return nil, "", err
	}
	e := new(big.Int).SetBytes(exponent)
	if !e.IsInt64() || e.Sign() <= 0 || e.Int64() > int64(^uint(0)>>1) {
		return nil, "", errors.New("invalid RSA exponent")
	}
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(e.Int64())}
	if key.N.Sign() <= 0 || key.N.BitLen() != 2048 || key.E < 2 {
		return nil, "", errors.New("invalid RSA public key")
	}
	_, expectedKid, err := JWKS(key)
	if err != nil || expectedKid != jwk.Kid {
		return nil, "", errors.New("JWK kid does not match its public key")
	}
	return key, jwk.Kid, nil
}

func VerifyPair(privateKey *rsa.PrivateKey, jwks []byte) (string, error) {
	if privateKey == nil {
		return "", errors.New("missing private key")
	}
	publicKey, kid, err := PublicKey(jwks)
	if err != nil {
		return "", err
	}
	if publicKey.N.Cmp(privateKey.N) != 0 || publicKey.E != privateKey.E {
		return "", errors.New("SSM private key and JWKS do not match")
	}
	return kid, nil
}

func Mint(privateKey *rsa.PrivateKey, kid string, claims Claims) (string, error) {
	header, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
		Kid string `json:"kid"`
	}{Alg: "RS256", Typ: "JWT", Kid: kid})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := b64u.EncodeToString(header) + "." + b64u.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + b64u.EncodeToString(signature), nil
}

func Verify(token string, publicKey *rsa.PublicKey) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("invalid compact JWT")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signature, err := b64u.DecodeString(parts[2])
	if err != nil {
		return err
	}
	return rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature)
}
