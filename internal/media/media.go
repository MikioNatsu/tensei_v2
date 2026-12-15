// Package media takes an uploaded source video for an episode, stores it, and
// (in the worker) transcodes it to HLS and switches the episode's hls_url.
// Publishing stays a separate step: a ready episode can still be a draft.
package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MikioNatsu/tensei_v2/internal/platform/db"
	"github.com/MikioNatsu/tensei_v2/internal/platform/queue"
	"github.com/MikioNatsu/tensei_v2/internal/platform/storage"
	"github.com/MikioNatsu/tensei_v2/internal/store"
)

// Source video formats accepted by Upload, by file extension.
var Extensions = map[string]bool{".mp4": true, ".m4v": true, ".mkv": true, ".mov": true, ".webm": true}

var (
	ErrNotFound  = errors.New("episode not found")
	ErrBusy      = errors.New("episode is being transcoded")
	ErrBadFormat = errors.New("unsupported video format")
)

// Enqueuer queues background jobs (queue.Client).
type Enqueuer interface {
	Enqueue(ctx context.Context, taskType string, payload any, opts ...asynq.Option) error
}

// Transcoder turns a source file into an HLS directory and reads its length.
type Transcoder interface {
	TranscodeToHLS(ctx context.Context, inputPath, outputDir string) (string, error)
	Probe(ctx context.Context, inputPath string) (int, error)
}

type ffmpeg struct{ storage.VideoProcessor }

func (ffmpeg) Probe(ctx context.Context, p string) (int, error) { return storage.Probe(ctx, p) }

// FFmpeg is the real transcoder.
func FFmpeg() Transcoder { return ffmpeg{storage.NewFFmpegProcessor()} }

type Service struct {
	pool  *pgxpool.Pool
	q     *store.Queries
	blobs storage.Blobs
	jobs  Enqueuer
	tc    Transcoder
	log   *slog.Logger
	now   func() time.Time
	tmp   string
}

type Options struct {
	Pool  *pgxpool.Pool
	Blobs storage.Blobs
	Jobs  Enqueuer   // API side; nil in the worker
	Codec Transcoder // worker side; defaults to FFmpeg
	Log   *slog.Logger
	Now   func() time.Time
	// TempDir holds downloads and transcoder output (default os.TempDir()).
	TempDir string
}

func NewService(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Codec == nil {
		o.Codec = FFmpeg()
	}
	return &Service{pool: o.Pool, q: store.New(o.Pool), blobs: o.Blobs, jobs: o.Jobs, tc: o.Codec, log: o.Log,
		now: o.Now, tmp: o.TempDir}
}

// Job is the media:transcode payload.
type Job struct {
	EpisodeID int64  `json:"episode_id"`
	SourceKey string `json:"source_key"`
}

// Upload stores a source video for an episode and queues its transcode.
// actorID and ipHash go to the audit log.
func (s *Service) Upload(ctx context.Context, episodeID int64, filename string, r io.Reader, size int64, actorID int64, ipHash string) (store.Episode, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if !Extensions[ext] {
		return store.Episode{}, ErrBadFormat
	}
	e, err := s.q.AdminGetEpisode(ctx, episodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Episode{}, ErrNotFound
	} else if err != nil {
		return store.Episode{}, err
	}
	if e.MediaState == "processing" {
		return store.Episode{}, ErrBusy
	}
	key := fmt.Sprintf("sources/ep-%d/%d%s", episodeID, s.now().UnixNano(), ext)
	if err := s.blobs.Put(ctx, key, r, size, storage.ContentType(filename)); err != nil {
		return store.Episode{}, fmt.Errorf("store source: %w", err)
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.SetEpisodeSource(ctx, store.SetEpisodeSourceParams{ID: episodeID, SourceKey: key}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"source": key, "bytes": size, "previous": e.SourceKey})
		return q.InsertAudit(ctx, store.InsertAuditParams{
			ActorID: &actorID, Action: "episode.upload", TargetType: "episode",
			TargetID: strconv.FormatInt(episodeID, 10), Payload: payload, IpHash: ipHash,
		})
	})
	if err != nil {
		return store.Episode{}, err
	}
	if s.jobs != nil {
		// A few retries; a source that keeps failing stays "failed" with its error.
		if err := s.jobs.Enqueue(ctx, queue.TypeMediaTranscode, Job{EpisodeID: episodeID, SourceKey: key},
			asynq.MaxRetry(2), asynq.Timeout(2*time.Hour), asynq.Queue("low")); err != nil {
			return store.Episode{}, fmt.Errorf("queue transcode: %w", err)
		}
	}
	return s.q.AdminGetEpisode(ctx, episodeID)
}

// Retranscode queues the stored source again (after a failure).
func (s *Service) Retranscode(ctx context.Context, episodeID int64) error {
	e, err := s.q.AdminGetEpisode(ctx, episodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if e.SourceKey == "" {
		return ErrNotFound
	}
	if e.MediaState == "processing" {
		return ErrBusy
	}
	if err := s.q.SetEpisodeMediaState(ctx, store.SetEpisodeMediaStateParams{ID: episodeID, MediaState: "uploaded"}); err != nil {
		return err
	}
	if s.jobs == nil {
		return nil
	}
	return s.jobs.Enqueue(ctx, queue.TypeMediaTranscode, Job{EpisodeID: episodeID, SourceKey: e.SourceKey},
		asynq.MaxRetry(2), asynq.Timeout(2*time.Hour), asynq.Queue("low"))
}

// Transcode runs one job (worker). A job whose source was replaced by a newer
// upload is skipped.
func (s *Service) Transcode(ctx context.Context, j Job) error {
	e, err := s.q.AdminGetEpisode(ctx, j.EpisodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted meanwhile
	} else if err != nil {
		return err
	}
	if e.SourceKey != j.SourceKey {
		return nil
	}
	if err := s.q.SetEpisodeMediaState(ctx, store.SetEpisodeMediaStateParams{ID: e.ID, MediaState: "processing"}); err != nil {
		return err
	}
	url, secs, err := s.transcode(ctx, e)
	if err != nil {
		msg := err.Error()
		if len(msg) > 300 {
			msg = msg[len(msg)-300:] // ffmpeg puts the cause last
		}
		if uerr := s.q.SetEpisodeMediaState(context.WithoutCancel(ctx), store.SetEpisodeMediaStateParams{
			ID: e.ID, MediaState: "failed", MediaError: msg,
		}); uerr != nil {
			s.log.Error("media: mark failed", "episode", e.ID, "err", uerr)
		}
		return err
	}
	// The source may have been replaced while this ran; only the newest wins.
	cur, err := s.q.AdminGetEpisode(ctx, e.ID)
	if err != nil || cur.SourceKey != j.SourceKey {
		return err
	}
	if err := s.q.SetEpisodeMedia(ctx, store.SetEpisodeMediaParams{ID: e.ID, HlsUrl: url, DurationSeconds: int32(secs)}); err != nil {
		return err
	}
	s.log.Info("media: episode ready", "episode", e.ID, "seconds", secs)
	return nil
}

func (s *Service) transcode(ctx context.Context, e store.Episode) (string, int, error) {
	work, err := os.MkdirTemp(s.tmp, fmt.Sprintf("tensei-ep-%d-", e.ID))
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(work)

	src := filepath.Join(work, "source"+filepath.Ext(e.SourceKey))
	if err := s.download(ctx, e.SourceKey, src); err != nil {
		return "", 0, err
	}
	secs, err := s.tc.Probe(ctx, src)
	if err != nil {
		return "", 0, err
	}
	out := filepath.Join(work, "hls")
	if _, err := s.tc.TranscodeToHLS(ctx, src, out); err != nil {
		return "", 0, err
	}
	prefix := fmt.Sprintf("hls/ep-%d/%d", e.ID, s.now().UnixNano())
	if err := s.blobs.PutDir(ctx, prefix, out); err != nil {
		return "", 0, fmt.Errorf("upload hls: %w", err)
	}
	return s.blobs.URL(prefix + "/master.m3u8"), secs, nil
}

func (s *Service) download(ctx context.Context, key, dst string) error {
	r, err := s.blobs.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("read source: %w", err)
	}
	defer r.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return fmt.Errorf("read source: %w", err)
	}
	return f.Close()
}
