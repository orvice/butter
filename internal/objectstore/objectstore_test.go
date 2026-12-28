package objectstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/objectstore"
)

func testStore(t *testing.T, store objectstore.Store) {
	ctx := t.Context()
	data := bytes.Repeat([]byte{0, 0xff, 'x'}, 1<<20)
	if err := store.Put(ctx, "a", "image/png", data); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.Put(ctx, "b", "", []byte("b")); err != nil {
		t.Fatalf("Put without a content type: %v", err)
	}
	if got, err := store.Get(ctx, "a"); err != nil || !bytes.Equal(got, data) {
		t.Errorf("Get returned %d bytes, %v", len(got), err)
	}
	if _, err := store.Get(ctx, "nope"); !errors.Is(err, objectstore.ErrNotFound) {
		t.Errorf("a missing object: err = %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, nil); err != nil {
		t.Errorf("deleting nothing: %v", err)
	}
	for range 2 { // the second time they no longer exist
		if err := store.Delete(ctx, []string{"a", "nope"}); err != nil {
			t.Errorf("Delete: %v", err)
		}
	}
	if _, err := store.Get(ctx, "a"); !errors.Is(err, objectstore.ErrNotFound) {
		t.Errorf("a deleted object: err = %v, want ErrNotFound", err)
	}
	if got, err := store.Get(ctx, "b"); err != nil || string(got) != "b" {
		t.Errorf("the other object = %q, %v", got, err)
	}
	keys := make([]string, 0, 1100) // more than one S3 request takes
	for i := range cap(keys) {
		keys = append(keys, fmt.Sprintf("many/%d", i))
	}
	last := keys[len(keys)-1]
	if err := store.Put(ctx, last, "", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, append(keys, "b")); err != nil {
		t.Errorf("deleting many: %v", err)
	}
	if _, err := store.Get(ctx, last); !errors.Is(err, objectstore.ErrNotFound) {
		t.Errorf("the last of many: err = %v, want ErrNotFound", err)
	}
}

func TestMemory(t *testing.T) { testStore(t, objectstore.NewMemory()) }

// TestS3 runs against the S3 server at BUTTER_TEST_S3_ENDPOINT, with
// BUTTER_TEST_S3_ACCESS_KEY, BUTTER_TEST_S3_SECRET_KEY and an existing
// BUTTER_TEST_S3_BUCKET. It is skipped without them.
func TestS3(t *testing.T) {
	endpoint := os.Getenv("BUTTER_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("BUTTER_TEST_S3_ENDPOINT not set; skipping S3 integration test")
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(endpoint), UsePathStyle: true, Region: "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("BUTTER_TEST_S3_ACCESS_KEY"), os.Getenv("BUTTER_TEST_S3_SECRET_KEY"), ""),
	})
	testStore(t, objectstore.NewS3(client, os.Getenv("BUTTER_TEST_S3_BUCKET"), "/test-"+uuid.NewString()+"/"))
}

type refusingClient struct{ objectstore.S3Client }

func (refusingClient) DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	return &s3.DeleteObjectsOutput{Errors: []types.Error{{Key: aws.String("p/a"), Message: aws.String("Access Denied")}}}, nil
}

// S3 answers 200 even when it deletes none of the objects.
func TestS3ReportsRefusedDeletes(t *testing.T) {
	if err := objectstore.NewS3(refusingClient{}, "bucket", "p").Delete(t.Context(), []string{"a"}); err == nil {
		t.Error("a refused delete was reported as done")
	}
}
