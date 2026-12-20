package signing

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/thoughtful-za/signing/internal/cryptoutil"
)

// HashSigner signs a 32-byte SHA-256 digest. The private key never leaves the signer.
type HashSigner interface {
	SignHash(ctx context.Context, digest [32]byte) ([]byte, error)
	PublicKeyPEM() string
}

// LocalSigner is a development and test signer using an in-memory RSA key.
type LocalSigner struct {
	key *rsa.PrivateKey
}

func NewLocalSigner() (*LocalSigner, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return &LocalSigner{key: key}, nil
}

func (s *LocalSigner) SignHash(_ context.Context, digest [32]byte) ([]byte, error) {
	return rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
}

func (s *LocalSigner) PublicKeyPEM() string {
	return "local-dev-rsa"
}

func (s *LocalSigner) Verify(digest [32]byte, sig []byte) error {
	return rsa.VerifyPKCS1v15(&s.key.PublicKey, crypto.SHA256, digest[:], sig)
}

// SQSBridgeSigner sends only the 32-byte hash to the office USB-token bridge.
type SQSBridgeSigner struct {
	Client       *sqs.Client
	RequestsURL  string
	ResponsesURL string
	Timeout      time.Duration
}

type hashRequest struct {
	JobID string `json:"jobId"`
	Hash  string `json:"hash"`
}

type hashResponse struct {
	JobID     string `json:"jobId"`
	Signature string `json:"signature"`
	Error     string `json:"error,omitempty"`
}

func (s *SQSBridgeSigner) SignHash(ctx context.Context, digest [32]byte) ([]byte, error) {
	jobID, err := cryptoutil.RandomHex(12)
	if err != nil {
		return nil, err
	}
	body, _ := json.Marshal(hashRequest{JobID: jobID, Hash: base64.StdEncoding.EncodeToString(digest[:])})
	_, err = s.Client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(s.RequestsURL),
		MessageBody: aws.String(string(body)),
	})
	if err != nil {
		return nil, err
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 20 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		out, err := s.Client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:            aws.String(s.ResponsesURL),
			MaxNumberOfMessages: 5,
			WaitTimeSeconds:     2,
		})
		if err != nil {
			return nil, err
		}
		for _, msg := range out.Messages {
			var resp hashResponse
			if err := json.Unmarshal([]byte(aws.ToString(msg.Body)), &resp); err != nil {
				continue
			}
			if resp.JobID != jobID {
				continue
			}
			_, _ = s.Client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
				QueueUrl:      aws.String(s.ResponsesURL),
				ReceiptHandle: msg.ReceiptHandle,
			})
			if resp.Error != "" {
				return nil, fmt.Errorf("token bridge: %s", resp.Error)
			}
			return base64.StdEncoding.DecodeString(resp.Signature)
		}
	}
	return nil, fmt.Errorf("timed out waiting for token bridge")
}

func (s *SQSBridgeSigner) PublicKeyPEM() string { return "" }

func Digest(pdf []byte) [32]byte {
	return sha256.Sum256(pdf)
}
