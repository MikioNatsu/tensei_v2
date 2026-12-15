package storage

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type VideoProcessor interface {
	TranscodeToHLS(ctx context.Context, inputPath, outputDir string) (string, error)
	GenerateThumbnail(ctx context.Context, inputPath, outputPath string, atSeconds int) error
}

type ffmpegProcessor struct{}

func NewFFmpegProcessor() VideoProcessor {
	return &ffmpegProcessor{}
}

func (p *ffmpegProcessor) TranscodeToHLS(ctx context.Context, inputPath, outputDir string) (string, error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create hls directory: %w", err)
	}

	masterPlaylist := filepath.Join(outputDir, "master.m3u8")
	segmentPattern := filepath.Join(outputDir, "segment_%03d.ts")

	// Standard HLS packaging using ffmpeg
	args := []string{
		"-i", inputPath,
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "23",
		"-c:a", "aac",
		"-b:a", "128k",
		"-hls_time", "6",
		"-hls_playlist_type", "vod",
		"-hls_segment_filename", segmentPattern,
		masterPlaylist,
	}

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg failed: %s: %w", string(out), err)
	}

	return masterPlaylist, nil
}

func (p *ffmpegProcessor) GenerateThumbnail(ctx context.Context, inputPath, outputPath string, atSeconds int) error {
	args := []string{
		"-ss", fmt.Sprintf("%d", atSeconds),
		"-i", inputPath,
		"-vframes", "1",
		"-q:v", "2",
		"-y",
		outputPath,
	}

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg thumbnail failed: %s: %w", string(out), err)
	}
	return nil
}

// Probe returns a video's duration in whole seconds (ffprobe).
func Probe(ctx context.Context, inputPath string) (int, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", inputPath).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	var secs float64
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%g", &secs); err != nil {
		return 0, fmt.Errorf("ffprobe duration %q: %w", strings.TrimSpace(string(out)), err)
	}
	return int(secs + 0.5), nil
}
