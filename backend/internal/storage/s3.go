package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	tmtypes "github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// S3Config configures S3RecordingStorage.
type S3Config struct {
	Bucket string
	Region string
	// Prefix is prepended to every key (e.g. "uat/"); optional.
	Prefix string
	// KMSKeyID selects SSE-KMS; empty uses SSE-S3 (AES256).
	KMSKeyID string
	// Endpoint overrides the S3 endpoint (S3-compatible services, tests). Empty = AWS.
	Endpoint     string
	UsePathStyle bool
	// Credentials, when set, replaces the default AWS credential chain (tests
	// only). In deployments credentials come from the default chain: IAM role
	// (EC2/ECS/EKS), environment, or shared configuration — never from this
	// application's own settings.
	Credentials aws.CredentialsProvider
	// HTTPClient overrides the HTTP client (tests).
	HTTPClient *http.Client
}

// S3RecordingStorage stores recordings in an S3 bucket (UAT and production).
// Objects are private; clients only ever receive time-limited presigned URLs.
type S3RecordingStorage struct {
	client   *s3.Client
	presign  *s3.PresignClient
	uploader *transfermanager.Client
	bucket   string
	prefix   string
	kmsKeyID string
}

// NewS3 creates the store and verifies that the bucket is reachable with the
// configured credentials (HeadBucket), so a broken configuration fails at
// startup rather than at the first recording.
func NewS3(ctx context.Context, c S3Config) (*S3RecordingStorage, error) {
	if c.Bucket == "" || c.Region == "" {
		return nil, errors.New("s3 recording storage: bucket and region are required")
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(c.Region)}
	if c.Credentials != nil {
		opts = append(opts, awsconfig.WithCredentialsProvider(c.Credentials))
	}
	if c.HTTPClient != nil {
		opts = append(opts, awsconfig.WithHTTPClient(c.HTTPClient))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("s3 recording storage: load AWS configuration: %w", err)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if c.Endpoint != "" {
			o.BaseEndpoint = aws.String(c.Endpoint)
			// S3-compatible services may not support the newer default checksums.
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		}
		o.UsePathStyle = c.UsePathStyle
	})
	s := &S3RecordingStorage{
		client:   client,
		presign:  s3.NewPresignClient(client),
		uploader: transfermanager.New(client),
		bucket:   c.Bucket,
		prefix:   strings.TrimPrefix(c.Prefix, "/"),
		kmsKeyID: c.KMSKeyID,
	}
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(c.Bucket)}); err != nil {
		return nil, fmt.Errorf("s3 recording storage: bucket %q is not accessible: %w", c.Bucket, err)
	}
	return s, nil
}

func (s *S3RecordingStorage) Name() string { return "s3" }

func (s *S3RecordingStorage) objectKey(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return s.prefix + key, nil
}

// Put uploads an object (multipart for large files) with server-side encryption.
func (s *S3RecordingStorage) Put(ctx context.Context, key string, r io.Reader, o PutOptions) error {
	k, err := s.objectKey(key)
	if err != nil {
		return err
	}
	in := &transfermanager.UploadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(k), Body: r}
	if o.ContentType != "" {
		in.ContentType = aws.String(o.ContentType)
	}
	if s.kmsKeyID != "" {
		in.ServerSideEncryption = tmtypes.ServerSideEncryptionAwsKms
		in.SSEKMSKeyID = aws.String(s.kmsKeyID)
	} else {
		in.ServerSideEncryption = tmtypes.ServerSideEncryptionAes256
	}
	if _, err := s.uploader.UploadObject(ctx, in); err != nil {
		return fmt.Errorf("s3 put: %w", err)
	}
	return nil
}

// Open streams an object.
func (s *S3RecordingStorage) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	k, err := s.objectKey(key)
	if err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(k)})
	if isNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("s3 get: %w", err)
	}
	return out.Body, nil
}

// Delete removes an object (S3 deletes are idempotent).
func (s *S3RecordingStorage) Delete(ctx context.Context, key string) error {
	k, err := s.objectKey(key)
	if err != nil {
		return err
	}
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(k)}); err != nil && !isNotFound(err) {
		return fmt.Errorf("s3 delete: %w", err)
	}
	return nil
}

// DirectURL returns a presigned GET URL valid for ttl. It grants access to
// this one object only, and the caller's authorization is checked by the API
// before the URL is issued.
func (s *S3RecordingStorage) DirectURL(ctx context.Context, key string, ttl time.Duration, o URLOptions) (string, error) {
	k, err := s.objectKey(key)
	if err != nil {
		return "", err
	}
	in := &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(k)}
	if o.ContentType != "" {
		in.ResponseContentType = aws.String(o.ContentType)
	}
	disp := "inline"
	if o.Download {
		disp = "attachment"
	}
	if o.Filename != "" {
		disp = mime.FormatMediaType(disp, map[string]string{"filename": o.Filename})
	}
	in.ResponseContentDisposition = aws.String(disp)
	req, err := s.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("s3 presign: %w", err)
	}
	return req.URL, nil
}

func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	var nsk *types.NoSuchKey
	var nf *types.NotFound
	if errors.As(err, &nsk) || errors.As(err, &nf) {
		return true
	}
	var api smithy.APIError
	return errors.As(err, &api) && (api.ErrorCode() == "NoSuchKey" || api.ErrorCode() == "NotFound")
}
