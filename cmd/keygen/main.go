package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/lizongti/lambda-jwt/internal/ssmkeys"
)

func run() error {
	check := flag.Bool("check", false, "validate existing parameters without creating them")
	prefix := flag.String("prefix", os.Getenv("SSM_PREFIX"), "SSM parameter prefix")
	profile := flag.String("profile", os.Getenv("PROFILE"), "AWS profile")
	region := flag.String("region", os.Getenv("REGION"), "AWS region")
	flag.Parse()
	if *prefix == "" {
		return fmt.Errorf("SSM_PREFIX or --prefix is required")
	}
	ctx := context.Background()
	options := []func(*config.LoadOptions) error{}
	if *profile != "" {
		options = append(options, config.WithSharedConfigProfile(*profile))
	}
	if *region != "" {
		options = append(options, config.WithRegion(*region))
	}
	cfg, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return err
	}
	client := ssm.NewFromConfig(cfg)
	if *check {
		material, err := ssmkeys.Load(ctx, client, *prefix)
		if err != nil {
			return fmt.Errorf("key check failed; run scripts/01-setup-key.sh first: %w", err)
		}
		fmt.Printf("status=valid kid=%s prefix=%s\n", material.KeyID, *prefix)
		return nil
	}
	material, status, err := ssmkeys.Ensure(ctx, client, *prefix)
	if err != nil {
		return err
	}
	names, _ := ssmkeys.ParameterNames(*prefix)
	fmt.Printf("status=%s kid=%s privateParameter=%s jwksParameter=%s\n", status, material.KeyID, names.PrivateKey, names.JWKS)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
