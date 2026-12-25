// Package blob checks that the artifact bucket is reachable.
//
// The S3 client is the AWS SDK for Go v2. Later changes reuse this client
// to store objects. This package never creates a bucket.
package blob

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Client talks to one bucket.
type Client struct {
	api    *s3.Client
	bucket string
}

// Settings are the S3 values needed to reach the bucket.
type Settings struct {
	Endpoint  string
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
	PathStyle bool
}

// New builds a client. It does not contact the bucket.
func New(s Settings) *Client {
	cfg := aws.Config{
		Region:      s.Region,
		Credentials: credentials.NewStaticCredentialsProvider(s.AccessKey, s.SecretKey, ""),
	}
	api := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(s.Endpoint)
		o.UsePathStyle = s.PathStyle
		o.Retryer = retry.NewStandard(func(so *retry.StandardOptions) {
			so.MaxAttempts = 1
		})
	})
	return &Client{api: api, bucket: s.Bucket}
}

// Bucket is the configured bucket name.
func (c *Client) Bucket() string {
	if c == nil {
		return ""
	}
	return c.bucket
}

// Ping sends a signed HeadBucket request. Success means the bucket exists
// and the credentials are accepted. Ping never creates the bucket.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.api == nil {
		return fmt.Errorf("bucket is not configured")
	}
	_, err := c.api.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(c.bucket)})
	if err != nil {
		return fmt.Errorf("bucket %s: %w", c.bucket, err)
	}
	return nil
}

// Wait retries Ping until the bucket answers or the timeout elapses.
func Wait(ctx context.Context, c *Client, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		last = c.Ping(ctx)
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("bucket %s not ready: %w", c.Bucket(), last)
		case <-time.After(time.Second):
		}
	}
}
