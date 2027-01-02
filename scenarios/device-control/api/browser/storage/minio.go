package storage

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executioninventory"
)

type minIO struct {
	ordinary
	client     *minio.Client
	bucketName string
}

// The SDK expects a host plus a separate TLS flag. Reject userinfo, paths
// and tokens before passing the endpoint to the SDK or recording an error.
func objectEndpoint(raw string) (string, bool, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", false, fmt.Errorf("MINIO_ENDPOINT must be a host with an optional HTTP or HTTPS scheme and port")
	}
	return u.Host, u.Scheme == "https", nil
}

func newMinIO(log *logrus.Logger) (StorageInterface, error) {
	endpoint := os.Getenv("MINIO_ENDPOINT")
	if endpoint == "" {
		// Try to get from resource env vars
		if port := os.Getenv("MINIO_PORT"); port != "" {
			host := os.Getenv("MINIO_HOST")
			if host == "" {
				host = "localhost"
			}
			endpoint = net.JoinHostPort(host, port)
		} else {
			return nil, fmt.Errorf("MINIO_ENDPOINT or MINIO_PORT environment variable is required")
		}
	}

	accessKey := os.Getenv("MINIO_ACCESS_KEY")
	if accessKey == "" {
		return nil, fmt.Errorf("MINIO_ACCESS_KEY environment variable not set")
	}

	secretKey := os.Getenv("MINIO_SECRET_KEY")
	if secretKey == "" {
		return nil, fmt.Errorf("MINIO_SECRET_KEY environment variable not set")
	}

	bucketName := os.Getenv("MINIO_BUCKET_NAME")
	if bucketName == "" {
		return nil, fmt.Errorf("MINIO_BUCKET_NAME environment variable not set")
	}

	host, secure, err := objectEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	client, err := minio.New(host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create MinIO client: %w", err)
	}

	bucket := &minIO{client: client, bucketName: bucketName}

	// Ensure bucket exists
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bucket.ensureBucket(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure bucket exists: %w", err)
	}

	// Store the identity in both the object key and the returned URL.
	// Neither credentials nor endpoint details enter the browser receipt.
	prefix := executioninventory.RemotePrefix(client.EndpointURL().String(), bucketName)
	if log != nil {
		log.WithField("namespace", prefix).Info("Browser evidence stored in MinIO")
	}
	return &objects{store: bucket, prefix: prefix}, nil
}

// ensureBucket ensures the screenshot bucket exists
func (m *minIO) ensureBucket(ctx context.Context) error {
	exists, err := m.client.BucketExists(ctx, m.bucketName)
	if err != nil {
		return fmt.Errorf("failed to check if bucket exists: %w", err)
	}

	if !exists {
		err = m.client.MakeBucket(ctx, m.bucketName, minio.MakeBucketOptions{})
		if err != nil {
			return fmt.Errorf("failed to create bucket: %w", err)
		}
	}

	return nil
}

func (m *minIO) put(ctx context.Context, name string, src io.Reader, size int64, media string) (string, error) {
	info, err := m.client.PutObject(ctx, m.bucketName, name, src, size, minio.PutObjectOptions{ContentType: media})
	if err != nil {
		return "", fmt.Errorf("store browser evidence in MinIO: %w", err)
	}
	if info.Size != size {
		return "", io.ErrUnexpectedEOF
	}
	return "", nil
}

func (m *minIO) open(ctx context.Context, name string) (io.ReadCloser, *ObjectInfo, error) {
	object, err := m.client.GetObject(ctx, m.bucketName, name, minio.GetObjectOptions{})
	if err != nil {
		return nil, nil, err
	}
	info, err := object.Stat()
	if err != nil {
		object.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, nil, os.ErrNotExist
		}
		return nil, nil, err
	}
	return object, &ObjectInfo{Size: info.Size, ContentType: info.ContentType}, nil
}

func (m *minIO) health(ctx context.Context) error {
	ok, err := m.client.BucketExists(ctx, m.bucketName)
	if err != nil {
		return fmt.Errorf("MinIO health check failed: %w", err)
	}
	if !ok {
		return fmt.Errorf("MinIO bucket is unavailable")
	}
	return nil
}
