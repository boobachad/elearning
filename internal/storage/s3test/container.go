// Package s3test provisions an ephemeral SeaweedFS S3-compatible container for integration tests.
package s3test

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// DefaultImage is the Apache-2.0 SeaweedFS container image used for local S3 tests.
	DefaultImage = "chrislusf/seaweedfs:4.55"
	// DefaultAccessKey is the static S3 access key configured on the test container.
	DefaultAccessKey = "seaweedadmin"
	// DefaultSecretKey is the static S3 secret key configured on the test container.
	DefaultSecretKey = "seaweedadmin_dev_password"
)

var (
	sharedOnce     sync.Once
	sharedEndpoint string
	sharedAccess   string
	sharedSecret   string
	errShared      error
)

// Endpoint returns an S3-compatible endpoint, credentials, and an isolated bucket name for the test.
// When S3_TEST_ENDPOINT is set, tests run against that external endpoint instead of launching Docker.
func Endpoint(t *testing.T, bucketPrefix string) (endpoint, accessKey, secretKey, bucket string) {
	t.Helper()

	sharedOnce.Do(func() {
		if ext := strings.TrimSpace(os.Getenv("S3_TEST_ENDPOINT")); ext != "" {
			sharedEndpoint = ext
			sharedAccess = envOrDefault("S3_TEST_ACCESS_KEY", DefaultAccessKey)
			sharedSecret = envOrDefault("S3_TEST_SECRET_KEY", DefaultSecretKey)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		req := testcontainers.ContainerRequest{
			Image:        DefaultImage,
			ExposedPorts: []string{"8333/tcp"},
			Cmd:          []string{"mini", "-dir=/data", "-admin.allowInsecureBind=false", "-webdav=false"},
			Env: map[string]string{
				"AWS_ACCESS_KEY_ID":     DefaultAccessKey,
				"AWS_SECRET_ACCESS_KEY": DefaultSecretKey,
			},
			WaitingFor: wait.ForHTTP("/healthz").
				WithPort("8333/tcp").
				WithStartupTimeout(2 * time.Minute),
		}

		ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
			ContainerRequest: req,
			Started:          true,
		})
		if err != nil {
			errShared = fmt.Errorf("start seaweedfs container: %w", err)
			return
		}

		host, err := ctr.Host(ctx)
		if err != nil {
			errShared = fmt.Errorf("resolve seaweedfs host: %w", err)
			return
		}
		mappedPort, err := ctr.MappedPort(ctx, "8333/tcp")
		if err != nil {
			errShared = fmt.Errorf("resolve seaweedfs S3 port: %w", err)
			return
		}

		sharedEndpoint = net.JoinHostPort(host, mappedPort.Port())
		sharedAccess = DefaultAccessKey
		sharedSecret = DefaultSecretKey
	})

	if errShared != nil {
		t.Fatalf("initialize test s3 endpoint: %v", errShared)
	}

	prefix := strings.TrimSpace(bucketPrefix)
	if prefix == "" {
		prefix = "test"
	}
	bucket = prefix + "-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	return sharedEndpoint, sharedAccess, sharedSecret, bucket
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
