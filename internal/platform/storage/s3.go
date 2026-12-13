package storage

import (
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type S3Client struct {
	client    *minio.Client
	bucket    string
	publicURL string
}

type S3Config struct {
	Endpoint        string // e.g., "ewr1.vultrobjects.com"
	AccessKeyID     string
	SecretAccessKey string
	BucketName      string
	UseSSL          bool
	PublicURLBase   string // e.g., "https://storage.tensei.uz" or Cloudflare CDN URL
}

func NewS3Client(cfg S3Config) (*S3Client, error) {
	if cfg.Endpoint == "" || cfg.BucketName == "" {
		return nil, fmt.Errorf("s3 endpoint and bucket are required")
	}

	endpoint := strings.TrimPrefix(cfg.Endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")

	minioClient, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to init s3 client: %w", err)
	}

	publicURL := strings.TrimSuffix(cfg.PublicURLBase, "/")
	if publicURL == "" {
		scheme := "https"
		if !cfg.UseSSL {
			scheme = "http"
		}
		publicURL = fmt.Sprintf("%s://%s/%s", scheme, endpoint, cfg.BucketName)
	}

	return &S3Client{
		client:    minioClient,
		bucket:    cfg.BucketName,
		publicURL: publicURL,
	}, nil
}

func (s *S3Client) UploadFile(ctx context.Context, localFilePath, remoteKey, contentType string) (string, error) {
	file, err := os.Open(localFilePath)
	if err != nil {
		return "", fmt.Errorf("open file error: %w", err)
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return "", err
	}

	if contentType == "" {
		contentType = mime.TypeByExtension(filepath.Ext(localFilePath))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
	}

	_, err = s.client.PutObject(ctx, s.bucket, remoteKey, file, stat.Size(), minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("s3 upload error: %w", err)
	}

	return s.GetPublicURL(remoteKey), nil
}

func (s *S3Client) UploadStream(ctx context.Context, reader io.Reader, size int64, remoteKey, contentType string) (string, error) {
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	_, err := s.client.PutObject(ctx, s.bucket, remoteKey, reader, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("s3 upload stream error: %w", err)
	}

	return s.GetPublicURL(remoteKey), nil
}

func (s *S3Client) UploadHlsDirectory(ctx context.Context, localDir, remotePrefix string) ([]string, error) {
	var uploadedKeys []string

	err := filepath.Walk(localDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(localDir, path)
		if err != nil {
			return err
		}

		remoteKey := fmt.Sprintf("%s/%s", strings.TrimSuffix(remotePrefix, "/"), filepath.ToSlash(relPath))
		contentType := "application/octet-stream"
		if strings.HasSuffix(path, ".m3u8") {
			contentType = "application/vnd.apple.mpegurl"
		} else if strings.HasSuffix(path, ".ts") {
			contentType = "video/mp2t"
		}

		_, err = s.UploadFile(ctx, path, remoteKey, contentType)
		if err != nil {
			return err
		}
		uploadedKeys = append(uploadedKeys, remoteKey)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to upload hls directory: %w", err)
	}
	return uploadedKeys, nil
}

func (s *S3Client) DeleteFile(ctx context.Context, remoteKey string) error {
	return s.client.RemoveObject(ctx, s.bucket, remoteKey, minio.RemoveObjectOptions{})
}

func (s *S3Client) GetPublicURL(remoteKey string) string {
	return fmt.Sprintf("%s/%s", s.publicURL, strings.TrimPrefix(remoteKey, "/"))
}
