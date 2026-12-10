package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/google/uuid"
	"github.com/lizongti/lambda-jwt/internal/rsakeys"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

type options struct {
	issuer, scope, audience, subject, account string
	prefix, profile, region                   string
	lifetime                                  int
	expired, tamper, noClockSkew              bool
}

func run() error {
	var opts options
	flag.StringVar(&opts.issuer, "issuer", "", "JWT issuer")
	flag.StringVar(&opts.scope, "scope", "scp/payinadmin", "JWT scope")
	flag.StringVar(&opts.audience, "aud", "scp-admin", "JWT audience")
	flag.StringVar(&opts.subject, "sub", "sandbox-user-sk", "JWT subject")
	flag.StringVar(&opts.account, "account", "sandbox_operator", "account claim")
	flag.StringVar(&opts.prefix, "prefix", os.Getenv("SSM_PREFIX"), "SSM parameter prefix")
	flag.StringVar(&opts.profile, "profile", os.Getenv("PROFILE"), "AWS profile")
	flag.StringVar(&opts.region, "region", os.Getenv("REGION"), "AWS region")
	flag.IntVar(&opts.lifetime, "lifetime", 900, "token lifetime in seconds")
	flag.BoolVar(&opts.expired, "expired", false, "mint an expired token")
	flag.BoolVar(&opts.tamper, "tamper", false, "modify the payload after signing")
	flag.BoolVar(&opts.noClockSkew, "no-clock-skew", false, "do not backdate iat and nbf")
	flag.Parse()
	if opts.issuer == "" || opts.prefix == "" {
		return fmt.Errorf("--issuer and SSM_PREFIX or --prefix are required")
	}
	ctx := context.Background()
	loadOptions := []func(*config.LoadOptions) error{}
	if opts.profile != "" {
		loadOptions = append(loadOptions, config.WithSharedConfigProfile(opts.profile))
	}
	if opts.region != "" {
		loadOptions = append(loadOptions, config.WithRegion(opts.region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return err
	}
	material, err := ssmkeys.Load(ctx, ssm.NewFromConfig(cfg), opts.prefix)
	if err != nil {
		return err
	}
	token, err := mint(material, opts)
	if err != nil {
		return err
	}
	fmt.Println(token)
	return nil
}

func mint(material *ssmkeys.Material, opts options) (string, error) {
	now := time.Now().Unix()
	if opts.expired {
		now -= int64(opts.lifetime + 120)
	}
	skew := int64(30)
	if opts.noClockSkew {
		skew = 0
	}
	claims := rsakeys.Claims{
		Issuer: opts.issuer, Audience: opts.audience, Subject: opts.subject,
		Account: opts.account, Scope: opts.scope, IssuedAt: now - skew,
		NotBefore: now - skew, ExpiresAt: now + int64(opts.lifetime), JWTID: uuid.NewString(),
	}
	token, err := rsakeys.Mint(material.PrivateKey, material.KeyID, claims)
	if err != nil || !opts.tamper {
		return token, err
	}
	parts := strings.Split(token, ".")
	claims.Account = "forged_admin"
	claims.Scope = "scp/payinadmin scp/kycadmin"
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	parts[1] = base64.RawURLEncoding.EncodeToString(payload)
	return strings.Join(parts, "."), nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
