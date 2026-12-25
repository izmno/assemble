// Package blob stores artifact bytes in the configured bucket and checks
// that the bucket is reachable.
//
// The S3 client is the AWS SDK for Go v2. This package never creates a
// bucket. A request that fails or gets no answer within 8 seconds is an
// error.
package blob

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Timeout is how long a store, read, or delete may take, retries included.
const Timeout = 8 * time.Second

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

// Put writes body at key. The call fails when the bucket does not answer
// within Timeout.
func (c *Client) Put(ctx context.Context, key string, body []byte) error {
	if c == nil || c.api == nil {
		return fmt.Errorf("bucket is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	_, err := c.api.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String("text/markdown; charset=utf-8"),
	})
	if err != nil {
		return fmt.Errorf("put object: %w", err)
	}
	return nil
}

// Get reads the object at key.
func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	if c == nil || c.api == nil {
		return nil, fmt.Errorf("bucket is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	out, err := c.api.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("get object: %w", err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, fmt.Errorf("read object: %w", err)
	}
	return body, nil
}

// Delete removes the object at key. A missing object is not an error.
func (c *Client) Delete(ctx context.Context, key string) error {
	if c == nil || c.api == nil {
		return fmt.Errorf("bucket is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	_, err := c.api.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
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
