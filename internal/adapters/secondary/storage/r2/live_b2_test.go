package r2

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestBackblazeLivePutGetAndPresignedGet exercises real B2 S3 operations.
// It is intentionally opt-in and must only run in the dedicated GitHub Actions
// workflow with rotated credentials stored as repository Actions secrets.
func TestBackblazeLivePutGetAndPresignedGet(t *testing.T) {
	if os.Getenv("B2_LIVE_TEST") != "true" {
		t.Skip("set B2_LIVE_TEST=true to run the live Backblaze test")
	}

	required := []string{"S3_ENDPOINT", "S3_REGION", "S3_BUCKET", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"}
	values := make(map[string]string, len(required))
	for _, name := range required {
		values[name] = os.Getenv(name)
		if values[name] == "" {
			t.Fatalf("required environment variable %s is missing", name)
		}
	}

	client := &Client{
		Endpoint: values["S3_ENDPOINT"],
		Region: values["S3_REGION"],
		Bucket: values["S3_BUCKET"],
		AccessKeyID: values["S3_ACCESS_KEY_ID"],
		SecretAccessKey: values["S3_SECRET_ACCESS_KEY"],
		HTTP: &http.Client{Timeout: 30 * time.Second},
	}

	// A valid, deterministic 1x1 PNG. No user or production image is involved.
	payload, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jZ1sAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal("could not prepare test image")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	key := fmt.Sprintf("catalog/diagnostics/live-check-%d.png", time.Now().UTC().UnixNano())
	if err := client.Put(ctx, key, "image/png", payload); err != nil {
		t.Fatalf("B2 PutObject failed: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if err := client.Delete(cleanupCtx, key); err != nil {
			t.Logf("cleanup delete failed (test object may remain): %v", err)
		}
	}()

	direct, err := client.Get(ctx, key)
	if err != nil {
		t.Fatalf("B2 signed GetObject failed: %v", err)
	}
	if !bytes.Equal(direct, payload) {
		t.Fatalf("B2 GetObject returned different bytes: got=%d expected=%d", len(direct), len(payload))
	}
	t.Log("PASS: PutObject and authenticated GetObject returned identical bytes")

	signedURL, err := client.PresignGet(ctx, key, 5*time.Minute)
	if err != nil {
		t.Fatalf("presigned GET generation failed: %v", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		t.Fatal("could not create presigned GET request")
	}
	response, err := client.HTTP.Do(request)
	if err != nil {
		t.Fatalf("presigned GET request failed: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("presigned GET returned HTTP %d", response.StatusCode)
	}
	presigned, err := io.ReadAll(io.LimitReader(response.Body, 2*1024*1024))
	if err != nil {
		t.Fatal("could not read presigned GET response")
	}
	if !bytes.Equal(presigned, payload) {
		t.Fatalf("presigned GET returned different bytes: got=%d expected=%d", len(presigned), len(payload))
	}
	t.Log("PASS: Presigned GET returned the exact uploaded image bytes")
}
