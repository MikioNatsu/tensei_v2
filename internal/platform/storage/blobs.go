package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/minio/minio-go/v7"

	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
)

// Blobs stores uploaded source videos and their HLS output. Keys are
// slash-separated paths such as "sources/ep-1/1700000000.mp4" or
// "hls/ep-1/1700000000/master.m3u8".
type Blobs interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// PutDir uploads every file under dir to prefix/<relative path>.
	PutDir(ctx context.Context, prefix, dir string) error
	Delete(ctx context.Context, key string) error
	// URL is the public address of key (only hls/ keys are meant to be public).
	URL(key string) string
}

// ErrBadKey: the key is empty, absolute or escapes its root.
var ErrBadKey = errors.New("storage: bad key")

// CleanKey validates a blob key.
func CleanKey(key string) (string, error) {
	k := path.Clean("/" + key)[1:]
	if k == "" || k != key || strings.Contains(key, "\\") {
		return "", ErrBadKey
	}
	return k, nil
}

// ContentType guesses the type of an HLS or video file.
func ContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".m3u8":
		return "application/vnd.apple.mpegurl"
	case ".ts":
		return "video/mp2t"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	}
	return "application/octet-stream"
}

// ---------------------------------------------------------------- S3

func (s *S3Client) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	if _, err := CleanKey(key); err != nil {
		return err
	}
	if size <= 0 {
		size = -1 // unknown: minio streams it as a multipart upload
	}
	_, err := s.UploadStream(ctx, r, size, key, contentType)
	return err
}

func (s *S3Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if _, err := CleanKey(key); err != nil {
		return nil, err
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("s3 get: %w", err)
	}
	return obj, nil
}

func (s *S3Client) PutDir(ctx context.Context, prefix, dir string) error {
	if _, err := CleanKey(prefix); err != nil {
		return err
	}
	_, err := s.UploadHlsDirectory(ctx, dir, prefix)
	return err
}

func (s *S3Client) Delete(ctx context.Context, key string) error { return s.DeleteFile(ctx, key) }

func (s *S3Client) URL(key string) string { return s.GetPublicURL(key) }

// ---------------------------------------------------------------- local

// Local keeps blobs in a directory (development and tests).
type Local struct {
	dir string
	url string
}

// NewLocal stores under dir; publicURL is where Handler is mounted.
func NewLocal(dir, publicURL string) (*Local, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	return &Local{dir: abs, url: strings.TrimRight(publicURL, "/")}, nil
}

func (l *Local) path(key string) (string, error) {
	k, err := CleanKey(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(l.dir, filepath.FromSlash(k)), nil
}

func (l *Local) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func (l *Local) Get(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := l.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (l *Local) PutDir(ctx context.Context, prefix, dir string) error {
	if _, err := CleanKey(prefix); err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return l.Put(ctx, prefix+"/"+filepath.ToSlash(rel), f, 0, "")
	})
}

func (l *Local) Delete(_ context.Context, key string) error {
	p, err := l.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (l *Local) URL(key string) string { return l.url + "/" + strings.TrimPrefix(key, "/") }

// Handler serves the public part of the store (hls/) for mounting at the
// public URL's path. Source uploads are never served.
func (l *Local) Handler(mount string) http.Handler {
	fs := http.StripPrefix(strings.TrimRight(mount, "/")+"/hls/", http.FileServer(http.Dir(filepath.Join(l.dir, "hls"))))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r) // no directory listings
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if ct := ContentType(r.URL.Path); ct != "application/octet-stream" {
			w.Header().Set("Content-Type", ct)
		}
		fs.ServeHTTP(w, r)
	})
}

// Ensure both stores satisfy Blobs.
var (
	_ Blobs = (*S3Client)(nil)
	_ Blobs = (*Local)(nil)
)

// Open picks S3 when it is configured, else a local directory. For a local
// store it also returns the handler and the path to mount it at.
func Open(s3 config.S3Config, m config.MediaConfig) (Blobs, string, http.Handler, error) {
	if s3.Endpoint != "" && s3.Bucket != "" {
		c, err := NewS3Client(S3Config{
			Endpoint: s3.Endpoint, AccessKeyID: s3.AccessKeyID, SecretAccessKey: s3.SecretAccessKey,
			BucketName: s3.Bucket, UseSSL: s3.UseSSL, PublicURLBase: s3.PublicURL,
		})
		return c, "", nil, err
	}
	l, err := NewLocal(m.Dir, m.URL)
	if err != nil {
		return nil, "", nil, err
	}
	mount := "/media"
	if u, err := url.Parse(m.URL); err == nil && u.Path != "" && u.Path != "/" {
		mount = strings.TrimRight(u.Path, "/")
	}
	return l, mount, l.Handler(mount), nil
}
