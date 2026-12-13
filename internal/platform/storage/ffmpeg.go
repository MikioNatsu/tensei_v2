package storage

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
