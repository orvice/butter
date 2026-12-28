package agentfile

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type refusingS3 struct{ S3Client }

func (refusingS3) DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	return &s3.DeleteObjectsOutput{Errors: []types.Error{{Key: aws.String("a"), Message: aws.String("Access Denied")}}}, nil
}

func TestS3ContentStoreReportsRefusedDeletes(t *testing.T) {
	err := NewS3ContentStore("bucket", refusingS3{}, "").Delete(t.Context(), []string{"a", "b"})
	if err == nil || !strings.Contains(err.Error(), "Access Denied") {
		t.Fatalf("Delete = %v, want the refusal", err)
	}
}
