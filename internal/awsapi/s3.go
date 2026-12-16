package awsapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/s3control"
	s3controlTypes "github.com/aws/aws-sdk-go-v2/service/s3control/types"
)

type S3BucketsApi interface {
	ListBuckets(ctx context.Context, force bool) ([]types.Bucket, error)
	ListObjects(
		ctx context.Context,
		bucketName string,
		prefix string,
		force bool,
	) ([]types.Object, []types.CommonPrefix, error)
	DownloadFile(ctx context.Context, bucketName string, objectKey string, fileName string) error
	// UploadFile sends a local file to an object until the context ends
	UploadFile(ctx context.Context, input UploadInput) error
	// DeleteObject deletes an object. A bucket with versioning keeps its versions
	// and hides them behind a delete marker.
	DeleteObject(ctx context.Context, bucketName string, objectKey string) error
	GetObjectContent(ctx context.Context, bucketName string, objectKey string, maxBytes int64) ([]byte, error)
	GetBucketPolicy(ctx context.Context, bucketArn string, force bool) (string, error)
	GetBucketTags(
		ctx context.Context,
		bucketArn string, force bool,
	) ([]types.Tag, error)
	HeadBucket(
		ctx context.Context,
		bucketArn string, objectKey string, force bool,
	) (s3.HeadBucketOutput, error)
	HeadObject(
		ctx context.Context,
		bucketArn string, objectKey string, force bool,
	) (s3.HeadObjectOutput, error)
	// ListAccessPoints lists the access points of the account in the region,
	// sorted by name
	ListAccessPoints(ctx context.Context) ([]s3controlTypes.AccessPoint, error)
	// GetAccessPoint describes the access point of the ARN
	GetAccessPoint(ctx context.Context, accessPointArn string) (*s3control.GetAccessPointOutput, error)
	// GetAccessPointPolicy returns the policy document of the access point of
	// the ARN as json text, which is empty if it has no policy
	GetAccessPointPolicy(ctx context.Context, accessPointArn string) (string, error)
}

type s3BucketsApi struct {
	baseApi
	allbuckets       []types.Bucket
	objectsPaginator *s3.ListObjectsV2Paginator
}

func NewS3BucketsApi(
	clients *AwsApiClients,
	logger *log.Logger,
) S3BucketsApi {
	return &s3BucketsApi{
		baseApi:    baseApi{clients: clients, logger: logger},
		allbuckets: []types.Bucket{},
	}
}

func (inst *s3BucketsApi) ListBuckets(ctx context.Context, force bool) ([]types.Bucket, error) {
	if len(inst.allbuckets) > 0 && !force {
		return inst.allbuckets, nil
	}

	var paginator = s3.NewListBucketsPaginator(
		inst.clients.s3, &s3.ListBucketsInput{},
	)

	var result, err = collectPaginator(paginator.HasMorePages, func() ([]types.Bucket, error) {
		var output, err = paginator.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		return output.Buckets, nil
	})

	sortByKey(result, func(b types.Bucket) *string { return b.Name })

	inst.allbuckets = result

	return result, inst.logErr(err)
}

func (inst *s3BucketsApi) ListObjects(
	ctx context.Context,
	bucketName string,
	prefix string,
	force bool,
) ([]types.Object, []types.CommonPrefix, error) {
	if err := requireArg("bucket name", bucketName); err != nil {
		return nil, nil, err
	}

	var objPrefix = &prefix
	if len(prefix) == 0 {
		objPrefix = nil
	}

	var client = inst.clients.s3
	if force || inst.objectsPaginator == nil {
		inst.objectsPaginator = s3.NewListObjectsV2Paginator(
			client, &s3.ListObjectsV2Input{
				Bucket:    aws.String(bucketName),
				MaxKeys:   aws.Int32(200),
				Delimiter: aws.String("/"),
				Prefix:    objPrefix,
			})
	}

	if !inst.objectsPaginator.HasMorePages() {
		return nil, nil, fmt.Errorf("No more pages found")
	}

	var output, err = inst.objectsPaginator.NextPage(ctx)
	if err != nil {
		return nil, nil, inst.logErr(err)
	}

	return output.Contents, output.CommonPrefixes, nil
}

// openObject starts a download of an object. The caller must close the body.
func (inst *s3BucketsApi) openObject(
	ctx context.Context, bucketName string, objectKey string,
) (io.ReadCloser, error) {
	if err := requireArg("bucket name", bucketName); err != nil {
		return nil, err
	}

	if err := requireArg("object key", objectKey); err != nil {
		return nil, err
	}

	var result, err = inst.clients.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(objectKey),
	})
	if err != nil {
		inst.logger.Printf("Failed to get object: %v:%v, Error: %v\n", bucketName, objectKey, err)
		return nil, err
	}

	return result.Body, nil
}

// downloadFilePerm keeps what is downloaded to the user, as an object can hold
// anything
const downloadFilePerm = 0o600

// DownloadFile streams an object to a new local file without holding it in
// memory. It never replaces a file or writes through a link that is already
// there, and a file that could not be written in full is removed.
func (inst *s3BucketsApi) DownloadFile(
	ctx context.Context, bucketName string, objectKey string, fileName string,
) (err error) {
	if err = requireArg("file name", fileName); err != nil {
		return err
	}

	var body io.ReadCloser
	if body, err = inst.openObject(ctx, bucketName, objectKey); err != nil {
		return err
	}
	defer body.Close()

	var file *os.File
	file, err = os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, downloadFilePerm)
	if err != nil {
		inst.logger.Printf("Failed to create file: %v, Error: %v\n", fileName, err)
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists", fileName)
		}
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(fileName)
		}
	}()

	if _, err = io.Copy(file, body); err != nil {
		inst.logger.Printf("Failed to write object body: %v, Error: %v\n", objectKey, err)
		return err
	}

	return nil
}

// GetObjectContent reads a whole object into memory and fails if it is larger
// than maxBytes.
func (inst *s3BucketsApi) GetObjectContent(
	ctx context.Context, bucketName string, objectKey string, maxBytes int64,
) ([]byte, error) {
	var body, err = inst.openObject(ctx, bucketName, objectKey)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	content, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, inst.logErr(err)
	}
	if int64(len(content)) > maxBytes {
		return nil, fmt.Errorf("object is larger than %d bytes", maxBytes)
	}

	return content, nil
}

func (inst *s3BucketsApi) DeleteObject(ctx context.Context, bucketName string, objectKey string) error {
	if err := requireArg("bucket name", bucketName); err != nil {
		return err
	}
	if err := requireArg("object key", objectKey); err != nil {
		return err
	}

	var _, err = inst.clients.s3.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucketName),
		Key:    aws.String(objectKey),
	})
	return inst.logErr(err)
}

func (inst *s3BucketsApi) GetBucketPolicy(ctx context.Context, bucketArn string, force bool) (string, error) {
	var client = inst.clients.s3

	var output, err = client.GetBucketPolicy(ctx,
		&s3.GetBucketPolicyInput{
			Bucket: aws.String(bucketArn),
		})

	if err != nil {
		return "", inst.logErr(err)
	}

	return aws.ToString(output.Policy), nil
}

func (inst *s3BucketsApi) GetBucketTags(
	ctx context.Context,
	bucketArn string, force bool,
) ([]types.Tag, error) {
	var client = inst.clients.s3

	var output, err = client.GetBucketTagging(ctx,
		&s3.GetBucketTaggingInput{
			Bucket: aws.String(bucketArn),
		})

	if err != nil {
		return nil, inst.logErr(err)
	}

	return output.TagSet, nil
}

func (inst *s3BucketsApi) HeadBucket(
	ctx context.Context,
	bucketArn string, objectKey string, force bool,
) (s3.HeadBucketOutput, error) {
	var client = inst.clients.s3
	var empty = s3.HeadBucketOutput{}
	var output, err = client.HeadBucket(ctx,
		&s3.HeadBucketInput{
			Bucket: aws.String(bucketArn),
		})

	if err != nil {
		return empty, inst.logErr(err)
	}

	return *output, nil
}

func (inst *s3BucketsApi) HeadObject(
	ctx context.Context,
	bucketArn string, objectKey string, force bool,
) (s3.HeadObjectOutput, error) {
	var client = inst.clients.s3
	var empty = s3.HeadObjectOutput{}
	var output, err = client.HeadObject(ctx,
		&s3.HeadObjectInput{
			Bucket: aws.String(bucketArn),
			Key:    aws.String(objectKey),
		})

	if err != nil {
		return empty, inst.logErr(err)
	}

	return *output, nil
}
