package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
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
	srv, handler, err := build(cfg)
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		adapter := httpadapter.NewV2(withSPAFallback(handler, srv.PublicPageRedirect))
		lambda.Start(func(ctx context.Context, raw json.RawMessage) (any, error) {
			var probe struct {
				Records []struct {
					EventSource string `json:"eventSource"`
				} `json:"Records"`
			}
			if json.Unmarshal(raw, &probe) == nil && len(probe.Records) > 0 && probe.Records[0].EventSource == "aws:sqs" {
				var ev events.SQSEvent
				if err := json.Unmarshal(raw, &ev); err != nil {
					return nil, err
				}
				for _, rec := range ev.Records {
					var job struct {
						BusinessID string `json:"businessId"`
						PackageID  string `json:"packageId"`
						ActorID    string `json:"actorId"`
					}
					if err := json.Unmarshal([]byte(rec.Body), &job); err != nil {
						return nil, err
					}
					if err := srv.RunSecurityCheck(ctx, job.BusinessID, job.PackageID, job.ActorID); err != nil {
						return nil, err
					}
				}
				return map[string]string{"ok": "true"}, nil
			}
			var req events.APIGatewayV2HTTPRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, err
			}
			return adapter.ProxyWithContext(ctx, req)
		})
		return
	}
	log.Printf("signing.co.za API listening on %s", cfg.ListenAddr)
	log.Fatal(http.ListenAndServe(cfg.ListenAddr, withSPAFallback(handler, srv.PublicPageRedirect)))
}

func build(cfg appconfig.Config) (*httpapi.Server, http.Handler, error) {
	var st store.Store
	var n notify.Notifier
	var signer signing.HashSigner
	var sqsClient *sqs.Client

	if cfg.Store == "dynamodb" {
		awsCfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion(cfg.AWSRegion))
		if err != nil {
			return nil, nil, err
		}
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
		sqsClient = sqs.NewFromConfig(awsCfg)
		if cfg.SignerMode == "sqs" {
			signer = &signing.SQSBridgeSigner{
				Client: sqsClient, RequestsURL: cfg.HashRequestsURL, ResponsesURL: cfg.HashResponsesURL,
			}
		}
	} else {
		st = store.NewMemory()
		n = notify.NewMemory()
	}
	if signer == nil {
		local, err := signing.NewLocalSigner()
		if err != nil {
			return nil, nil, err
		}
		signer = local
	}
	if p, ok := n.(*notify.Production); ok {
		if names, ok := st.(store.ContactNameStore); ok {
			p.LookupContactName = func(ctx context.Context, phone string) (string, error) {
				found, err := names.ContactNames(ctx, []string{phone})
				if err != nil {
					return "", err
				}
				for _, name := range found {
					return name, nil
				}
				return "", nil
			}
		}
	}
	srv := httpapi.New(cfg, st, n, signer)
	if sqsClient != nil && cfg.SecurityQueueURL != "" {
		queue := cfg.SecurityQueueURL
		client := sqsClient
		srv.SecurityQueue = func(ctx context.Context, businessID, packageID, actorID string) error {
			body, _ := json.Marshal(map[string]string{"businessId": businessID, "packageId": packageID, "actorId": actorID})
			_, err := client.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: aws.String(queue), MessageBody: aws.String(string(body))})
			return err
		}
	}
	return srv, srv.Handler(), nil
}
