package anibridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	releaseURL    = "https://github.com/anibridge/anibridge-mappings/releases/download/v3/mappings.json.zst"
	maxCompressed = 32 << 20
	maxJSON       = 256 << 20
)

// Load uses the public release only when no local path was configured.
func Load(ctx context.Context, path string) (*Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source, err := open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open AniBridge snapshot: %w", err)
	}
	defer source.Close()
	data, err := io.ReadAll(io.LimitReader(source, maxCompressed+1))
	if err != nil {
		return nil, fmt.Errorf("read AniBridge snapshot: %w", err)
	}
	if len(data) > maxCompressed {
		return nil, errors.New("AniBridge snapshot exceeds 32 MiB")
	}
	z, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxJSON))
	if err != nil {
		return nil, fmt.Errorf("open AniBridge zstd stream: %w", err)
	}
	defer z.Close()
	r := &io.LimitedReader{R: z, N: maxJSON + 1}
	s, err := decode(ctx, r)
	if r.N == 0 {
		return nil, errors.New("AniBridge JSON exceeds 256 MiB")
	}
	if err != nil {
		return nil, fmt.Errorf("decode AniBridge snapshot: %w", err)
	}
	s.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

func open(ctx context.Context, path string) (io.ReadCloser, error) {
	if path != "" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("mapping path must be a regular file")
		}
		return os.Open(path)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) < 5 && req.URL.Scheme == "https" && req.URL.User == nil {
				switch req.URL.Host {
				case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
					req.Header.Del("Referer")
					return nil
				}
			}
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Transport errors can contain a signed GitHub release URL.
		return nil, errors.New("GitHub release download failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub release download returned HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}
