package ask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// FileBlobs keeps usage records as files under a local folder. It is only for
// local testing (ASK_LOG_DIR). In AWS the records go to the private S3 bucket.
type FileBlobs struct{ Dir string }

func (f FileBlobs) path(key string) (string, error) {
	if !strings.HasPrefix(key, LogPrefix) || strings.Contains(key, "..") {
		return "", errors.New("bad log key")
	}
	return filepath.Join(f.Dir, filepath.FromSlash(key)), nil
}

func (f FileBlobs) PutLogObject(_ context.Context, key string, body []byte) error {
	p, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, body, 0o600)
}

func (f FileBlobs) GetLogObject(_ context.Context, key string) ([]byte, error) {
	p, err := f.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}
