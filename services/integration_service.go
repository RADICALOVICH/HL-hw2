package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type AuditEvent struct {
	Action    string    `json:"action"`
	UserID    int       `json:"user_id"`
	Timestamp time.Time `json:"timestamp"`
}

type AuditLog struct {
	client *minio.Client
	bucket string
	events chan AuditEvent
	done   chan struct{}
	cancel context.CancelFunc
}

func NewAuditLog(ctx context.Context, endpoint, accessKey, secretKey, bucket string) (*AuditLog, error) {
	client, err := minio.New(endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(accessKey, secretKey, ""),
		Region:       "us-east-1",
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("configure S3: %w", err)
	}
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("check audit bucket: %w", err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: "us-east-1"}); err != nil {
			return nil, fmt.Errorf("create audit bucket: %w", err)
		}
	}

	workerContext, cancel := context.WithCancel(context.Background())
	audit := &AuditLog{client: client, bucket: bucket, events: make(chan AuditEvent, 256), done: make(chan struct{}), cancel: cancel}
	go audit.run(workerContext)
	return audit, nil
}

func (a *AuditLog) Enqueue(event AuditEvent) bool {
	select {
	case a.events <- event:
		return true
	default:
		return false
	}
}

// Close is called only after all HTTP handlers have returned.
func (a *AuditLog) Close(ctx context.Context) error {
	defer a.cancel()
	close(a.events)
	select {
	case <-a.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *AuditLog) run(ctx context.Context) {
	defer close(a.done)
	for event := range a.events {
		if ctx.Err() != nil {
			return
		}
		key, err := a.write(ctx, event)
		if err != nil {
			slog.Error("audit upload failed", "action", event.Action, "user_id", event.UserID, "key", key, "error", err)
			continue
		}
		slog.Info("audit object stored", "action", event.Action, "user_id", event.UserID, "key", key)
	}
}

func (a *AuditLog) write(ctx context.Context, event AuditEvent) (string, error) {
	key := fmt.Sprintf("audit/%s/%s-%s.json", event.Timestamp.Format("2006/01/02"), event.Action, rand.Text())
	body, err := json.Marshal(event)
	if err != nil {
		return key, err
	}

	// Keep the same object key on retries so an ambiguous response cannot
	// produce duplicate audit objects.
	for attempt := 1; attempt <= 3; attempt++ {
		uploadContext, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err = a.client.PutObject(uploadContext, a.bucket, key, bytes.NewReader(body), int64(len(body)),
			minio.PutObjectOptions{ContentType: "application/json"})
		cancel()
		if err == nil || ctx.Err() != nil {
			break
		}
	}
	return key, err
}
