// Package storage wraps the MinIO/S3 client used for leave-request
// supporting documents (medical certificates, etc).
package storage

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Client struct {
	mc     *minio.Client
	bucket string
}

func NewClient(endpoint, accessKey, secretKey, bucket string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parsing S3 endpoint: %w", err)
	}

	mc, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: u.Scheme == "https",
	})
	if err != nil {
		return nil, fmt.Errorf("creating minio client: %w", err)
	}

	return &Client{mc: mc, bucket: bucket}, nil
}

// EnsureBucket creates the configured bucket if it doesn't already exist.
func (c *Client) EnsureBucket(ctx context.Context) error {
	exists, err := c.mc.BucketExists(ctx, c.bucket)
	if err != nil {
		return fmt.Errorf("checking bucket: %w", err)
	}
	if exists {
		return nil
	}
	if err := c.mc.MakeBucket(ctx, c.bucket, minio.MakeBucketOptions{}); err != nil {
		return fmt.Errorf("creating bucket: %w", err)
	}
	return nil
}

// UploadDocument stores a leave-request document under a per-student prefix
// and returns the object key (not a URL — callers use PresignedGetURL to
// hand out a time-limited link when the document actually needs viewing).
func (c *Client) UploadDocument(ctx context.Context, studentID, filename string, r io.Reader, size int64, contentType string) (string, error) {
	safeName := sanitizeFilename(filename)
	objectKey := fmt.Sprintf("leave-docs/%s/%d-%s", studentID, time.Now().UnixNano(), safeName)

	_, err := c.mc.PutObject(ctx, c.bucket, objectKey, r, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("uploading document: %w", err)
	}
	return objectKey, nil
}

// PresignedGetURL returns a time-limited URL for viewing a stored document.
func (c *Client) PresignedGetURL(ctx context.Context, objectKey string, expiry time.Duration) (string, error) {
	u, err := c.mc.PresignedGetObject(ctx, c.bucket, objectKey, expiry, nil)
	if err != nil {
		return "", fmt.Errorf("presigning document URL: %w", err)
	}
	return u.String(), nil
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "..", "_")
	if name == "" {
		return "document"
	}
	return name
}
