package main

import (
	"time"
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/awslabs/aws-lambda-go-api-proxy/httpadapter"
	appconfig "github.com/thoughtful-za/signing/internal/config"
	"github.com/thoughtful-za/signing/internal/httpapi"
	"github.com/thoughtful-za/signing/internal/notify"
	"github.com/thoughtful-za/signing/internal/signing"
	"github.com/thoughtful-za/signing/internal/store"
)

func main() {
	cfg, err := appconfig.Load()
	if err != nil {
		log.Fatal(err)
	}
	handler, err := build(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		adapter := httpadapter.NewV2(withSPAFallback(handler))
		lambda.Start(func(ctx context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
			return adapter.ProxyWithContext(ctx, req)
		})
		return
	}
	log.Printf("signing.co.za API listening on %s", cfg.ListenAddr)
	log.Fatal(http.ListenAndServe(cfg.ListenAddr, withSPAFallback(handler)))
}

func build(cfg appconfig.Config) (http.Handler, error) {
	var st store.Store
	var n notify.Notifier
	var signer signing.HashSigner

	if cfg.Store == "dynamodb" {
		awsCfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion(cfg.AWSRegion))
		if err != nil {
			return nil, err
		}
		// Retry throttled DynamoDB calls with exponential backoff and full
		// jitter. Throttling retries start from a 1 s base, so each wait is at
		// most 1 s here: five attempts wait at most about 4 s per call, and a
		// request makes several calls. The request context ends with the
		// Lambda's 29 s limit, which stops retries early. A call that still
		// fails is answered with 503 and Retry-After.
		dyn := store.NewDynamo(dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
			o.Retryer = retry.NewStandard(func(so *retry.StandardOptions) {
				so.MaxAttempts = 5
				so.MaxBackoff = time.Second
			})
		}), cfg.TableName)
		if cfg.DocsBucket != "" {
			s3c := s3.NewFromConfig(awsCfg)
			dyn.WithBlobs(
				func(ctx context.Context, b store.Blob) error {
					_, err := s3c.PutObject(ctx, &s3.PutObjectInput{
						Bucket: &cfg.DocsBucket, Key: &b.Key, Body: bytes.NewReader(b.Bytes), ContentType: &b.ContentType,
					})
					return err
				},
				func(ctx context.Context, key string) (store.Blob, error) {
					out, err := s3c.GetObject(ctx, &s3.GetObjectInput{Bucket: &cfg.DocsBucket, Key: &key})
					if err != nil {
						return store.Blob{}, err
					}
					defer out.Body.Close()
					buf, err := io.ReadAll(out.Body)
					if err != nil {
						return store.Blob{}, err
					}
					ct := "application/octet-stream"
					if out.ContentType != nil {
						ct = *out.ContentType
					}
					return store.Blob{Key: key, ContentType: ct, Bytes: buf}, nil
				},
				func(ctx context.Context, key string) error {
					_, err := s3c.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &cfg.DocsBucket, Key: &key})
					return err
				},
			)
		}
		st = dyn
		n = &notify.Production{
			SES: ses.NewFromConfig(awsCfg), From: cfg.SESFrom,
			RespondToken: cfg.RespondToken, RespondChannelID: cfg.RespondChannelID, RespondTemplate: cfg.RespondTemplate,
		}
		if cfg.SignerMode == "sqs" {
			signer = &signing.SQSBridgeSigner{
				Client: sqs.NewFromConfig(awsCfg), RequestsURL: cfg.HashRequestsURL, ResponsesURL: cfg.HashResponsesURL,
			}
		}
	} else {
		st = store.NewMemory()
		n = notify.NewMemory()
	}
	if signer == nil {
		local, err := signing.NewLocalSigner()
		if err != nil {
			return nil, err
		}
		signer = local
	}
	return httpapi.New(cfg, st, n, signer).Handler(), nil
}
