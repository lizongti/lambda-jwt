package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/google/uuid"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type verification struct {
	client   *http.Client
	material *ssmkeys.Material
	report   bytes.Buffer
	passes   int
	failures int
}

type result struct {
	status int
	body   []byte
	header http.Header
}

func (v *verification) check(name, expected, actual string) {
	verdict := "PASS"
	if expected != actual {
		verdict = "FAIL"
		v.failures++
	} else {
		v.passes++
	}
	line := fmt.Sprintf("%-52s expect=%-4s actual=%-4s %s\n", name, expected, actual, verdict)
	fmt.Print(line)
	v.report.WriteString(line)
}

func (v *verification) auxiliary(name string, err error) {
	verdict := "PASS"
	if err != nil {
		verdict = "FAIL"
		v.failures++
	}
	line := fmt.Sprintf("%s %s\n", name, verdict)
	fmt.Print(line)
	v.report.WriteString(line)
}

func (v *verification) request(method, url, token, origin string, preflight bool) result {
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return result{body: []byte(err.Error())}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if preflight {
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	} else if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := v.client.Do(req)
	if err != nil {
		return result{body: []byte(err.Error())}
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return result{status: response.StatusCode, header: response.Header, body: []byte(err.Error())}
	}
	return result{status: response.StatusCode, body: data, header: response.Header}
}

func (v *verification) mint(issuer, audience, scope string, expired, tamper bool) (string, error) {
	now := time.Now().Unix()
	if expired {
		now -= 1020
	}
	claims := rsakeys.Claims{
		Issuer: issuer, Audience: audience, Subject: "sandbox-user-sk", Account: "sandbox_operator",
		Scope: scope, IssuedAt: now - 30, NotBefore: now - 30,
		ExpiresAt: now + 900, JWTID: uuid.NewString(),
	}
	token, err := rsakeys.Mint(v.material.PrivateKey, v.material.KeyID, claims)
	if err != nil || !tamper {
		return token, err
	}
	parts := strings.Split(token, ".")
	claims.Account = "forged_admin"
	claims.Scope = "scp/payinadmin scp/kycadmin"
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	parts[1] = base64Raw(payload)
	return strings.Join(parts, "."), nil
}

func base64Raw(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func run() error {
	prefixFlag := flag.String("prefix", "", "SSM parameter prefix")
	flag.Parse()
	api := os.Getenv("PROTECTED_API_URL")
	demoAPI := os.Getenv("DEMO_API_URL")
	issuer := os.Getenv("ISSUER")
	issuerAPI := os.Getenv("ISSUER_API_URL")
	origin := os.Getenv("DEMO_ORIGIN")
	prefix := *prefixFlag
	if prefix == "" {
		prefix = os.Getenv("SSM_PREFIX")
	}
	if api == "" || demoAPI == "" || issuer == "" || issuerAPI == "" || origin == "" || prefix == "" {
		return fmt.Errorf("run 02-deploy.sh first: sandbox environment is incomplete")
	}
	ctx := context.Background()
	loadOptions := []func(*config.LoadOptions) error{}
	if profile := os.Getenv("PROFILE"); profile != "" {
		loadOptions = append(loadOptions, config.WithSharedConfigProfile(profile))
	}
	if region := os.Getenv("REGION"); region != "" {
		loadOptions = append(loadOptions, config.WithRegion(region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return err
	}
	material, err := ssmkeys.Load(ctx, ssm.NewFromConfig(cfg), prefix)
	if err != nil {
		return err
	}
	v := &verification{client: &http.Client{Timeout: 30 * time.Second}, material: material}
	if err := v.execute(api, demoAPI, issuer, issuerAPI, origin); err != nil {
		return err
	}
	if err := os.WriteFile("verify-report.txt", v.report.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("TOTAL: PASS=%d FAIL=%d  (report: verify-report.txt)\n", v.passes, v.failures)
	if v.failures != 0 {
		return fmt.Errorf("verification failed")
	}
	return nil
}

func (v *verification) execute(api, demoAPI, issuer, issuerAPI, origin string) error {
	const service = "payinadmin"
	path := "/api/" + service + "/v1/admin-callback-domain"
	fmt.Println("Minting tokens via SSM private key ...")
	token, err := v.mint(issuer, "scp-admin", "scp/payinadmin", false, false)
	if err != nil {
		return err
	}
	other, err := v.mint(issuer, "scp-admin", "scp/kycadmin", false, false)
	if err != nil {
		return err
	}
	expired, err := v.mint(issuer, "scp-admin", "scp/payinadmin", true, false)
	if err != nil {
		return err
	}
	badAudience, err := v.mint(issuer, "wrong-audience", "scp/payinadmin", false, false)
	if err != nil {
		return err
	}
	badIssuer, err := v.mint("https://evil.example.com/oidc", "scp-admin", "scp/payinadmin", false, false)
	if err != nil {
		return err
	}
	tampered, err := v.mint(issuer, "scp-admin", "scp/payinadmin", false, true)
	if err != nil {
		return err
	}

	fmt.Println("--- 7.3 a/b/c: token presence, scope ---")
	v.check("a. no token", "401", status(v.request(http.MethodPost, api+path, "", "", false)))
	valid := v.request(http.MethodPost, api+path, token, "", false)
	v.check("b. valid token", "200", status(valid))
	var echo struct {
		Claims map[string]string `json:"claims"`
	}
	err = json.Unmarshal(valid.body, &echo)
	if err == nil && echo.Claims["account"] != "sandbox_operator" {
		err = fmt.Errorf("claims not propagated")
	}
	if err == nil {
		fmt.Printf("   echo claims: sub=%s account=%s scope=%s aud=%s\n", echo.Claims["sub"], echo.Claims["account"], echo.Claims["scope"], echo.Claims["aud"])
	}
	v.auxiliary("b2. claims propagated to lambda", err)
	v.check("c. other-service token (scp/kycadmin)", "403", status(v.request(http.MethodPost, api+path, other, "", false)))

	fmt.Println("--- 7.3 d: alias path bypass ---")
	for _, alias := range []string{"live", "next", "prev", "latest"} {
		v.check("d. /"+alias+" without token", "401", status(v.request(http.MethodPost, api+"/"+alias+path, "", "", false)))
		v.check("d. /"+alias+" with token", "200", status(v.request(http.MethodPost, api+"/"+alias+path, token, "", false)))
	}

	fmt.Println("--- 7.3 e: CORS preflight without token (Origin = domain C) ---")
	for _, prefixPath := range []string{"", "/live", "/next", "/prev", "/latest"} {
		preflight := v.request(http.MethodOptions, api+prefixPath+"/api/"+service+"/v1/x", "", origin, true)
		actual := "OK"
		if preflight.status != 200 && preflight.status != 204 {
			actual = fmt.Sprint(preflight.status)
		}
		label := prefixPath
		if label == "" {
			label = "/"
		}
		v.check("e. preflight '"+label+"' status", "OK", actual)
		v.check("e. preflight '"+label+"' allow-origin", origin, preflight.header.Get("Access-Control-Allow-Origin"))
	}

	fmt.Println("--- 7.3 f/g: expiry, public notify route ---")
	v.check("f. expired token", "401", status(v.request(http.MethodPost, api+path, expired, "", false)))
	v.check("g. admin-notify-test without token", "200", status(v.request(http.MethodPost, api+"/api/payinadmin/v1/admin-notify-test", "", "", false)))

	fmt.Println("--- extra: forgery and issuer/audience confusion ---")
	v.check("h. wrong audience", "401", status(v.request(http.MethodPost, api+path, badAudience, "", false)))
	v.check("i. tampered payload", "401", status(v.request(http.MethodPost, api+path, tampered, "", false)))
	v.check("j. wrong issuer", "401", status(v.request(http.MethodPost, api+path, badIssuer, "", false)))
	discovery := v.request(http.MethodGet, issuer+"/.well-known/openid-configuration", "", "", false)
	v.check("k. discovery document", "200", status(discovery))
	var discoveryDocument struct {
		Issuer string `json:"issuer"`
	}
	err = json.Unmarshal(discovery.body, &discoveryDocument)
	if err == nil && discoveryDocument.Issuer != issuer {
		err = fmt.Errorf("discovery issuer mismatch")
	}
	if err == nil {
		fmt.Println("   discovery issuer =", discoveryDocument.Issuer)
	}
	v.auxiliary("k2. discovery issuer matches", err)
	jwks := v.request(http.MethodGet, issuer+"/jwks.json", "", "", false)
	v.check("l. jwks.json", "200", status(jwks))
	jwk, jwkErr := rsakeys.ParseDocument(jwks.body)
	if jwkErr == nil {
		_, jwkErr = rsakeys.VerifyPair(v.material.PrivateKey, jwks.body)
	}
	descriptor := "invalid"
	if jwkErr == nil {
		descriptor = strings.Join([]string{jwk.Kid, jwk.Alg, jwk.Kty, jwk.Use}, " ")
		publicKey, _, keyErr := rsakeys.PublicKey(jwks.body)
		if keyErr != nil {
			jwkErr = keyErr
		} else if verifyErr := rsakeys.Verify(token, publicKey); verifyErr != nil {
			jwkErr = verifyErr
		}
	}
	if jwkErr != nil {
		descriptor = jwkErr.Error()
	}
	v.check("l2. JWKS matches SSM key and token signature", v.material.KeyID+" RS256 RSA sig", descriptor)

	fmt.Println("--- cross-origin actual responses (Origin = domain C) ---")
	v.check("m. B 200 actual response ACAO", origin, v.request(http.MethodPost, api+path, token, origin, false).header.Get("Access-Control-Allow-Origin"))
	v.check("m. B 401 actual response ACAO", origin, v.request(http.MethodPost, api+path, "", origin, false).header.Get("Access-Control-Allow-Origin"))
	v.check("m. B 403 actual response ACAO", origin, v.request(http.MethodPost, api+path, other, origin, false).header.Get("Access-Control-Allow-Origin"))
	v.check("m. B public notify ACAO", origin, v.request(http.MethodPost, api+"/api/payinadmin/v1/admin-notify-test", "", origin, false).header.Get("Access-Control-Allow-Origin"))

	fmt.Println("--- issuer A: preflight and token endpoint CORS ---")
	v.check("n. A preflight /token ACAO", origin, v.request(http.MethodOptions, issuerAPI+"/token", "", origin, true).header.Get("Access-Control-Allow-Origin"))
	v.check("n. A POST /token ACAO", origin, v.request(http.MethodPost, issuerAPI+"/token", "", origin, false).header.Get("Access-Control-Allow-Origin"))

	fmt.Println("--- demo C: pages and generated config.js ---")
	v.check("o. C /demo/index.html", "200", status(v.request(http.MethodGet, demoAPI+"/demo/index.html", "", "", false)))
	v.check("o. C /demo/app.html", "200", status(v.request(http.MethodGet, demoAPI+"/demo/app.html", "", "", false)))
	configResult := v.request(http.MethodGet, demoAPI+"/demo/config.js", "", "", false)
	v.check("o. C /demo/config.js", "200", status(configResult))
	var browserConfig map[string]string
	configText := strings.TrimSpace(string(configResult.body))
	if _, after, found := strings.Cut(configText, "="); found {
		configText = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(after), ";"))
		err = json.Unmarshal([]byte(configText), &browserConfig)
	} else {
		err = fmt.Errorf("invalid config.js assignment")
	}
	wantToken := valueOr(os.Getenv("PUBLIC_ISSUER_URL"), issuerAPI) + "/token"
	wantAPI := valueOr(os.Getenv("PUBLIC_PROTECTED_URL"), api)
	if err == nil && (browserConfig["tokenEndpoint"] != wantToken || browserConfig["apiUrl"] != wantAPI) {
		err = fmt.Errorf("config.js points at unexpected A or B")
	}
	if err == nil {
		fmt.Printf("   config.js = %v\n", browserConfig)
	}
	v.auxiliary("o2. config.js points at A and B", err)
	v.check("o. C has no mint proxy route", "404", status(v.request(http.MethodPost, demoAPI+"/demo/mint", "", "", false)))
	return nil
}

func status(result result) string {
	if result.status == 0 {
		return "ERR"
	}
	return fmt.Sprint(result.status)
}

func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
