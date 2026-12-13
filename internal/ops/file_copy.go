package ops

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FileCopy copies or symlinks Src to Dst at the OS level without ever reading
// or logging file contents (critical for .env files containing secrets).
// When Exclusive is true, copying uses os.O_CREATE|os.O_EXCL|os.O_WRONLY so an
// existing destination file is never overwritten.
type FileCopy struct {
	Src       string
	Dst       string
	Symlink   bool
	Exclusive bool
	Mode      os.FileMode
}

func applyFileCopy(fc FileCopy) (undo func() error, err error) {
	if !filepath.IsAbs(fc.Src) || !filepath.IsAbs(fc.Dst) {
		return nil, errors.New("file copy requires absolute source and destination paths")
	}
	if err := os.MkdirAll(filepath.Dir(fc.Dst), 0o755); err != nil {
		return nil, fmt.Errorf("prepare destination dir: %w", err)
	}
	if fc.Symlink {
		if _, err := os.Lstat(fc.Dst); err == nil {
			return nil, fmt.Errorf("destination %s: %w", fc.Dst, os.ErrExist)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("check destination %s: %w", fc.Dst, err)
		}
		if _, err := os.Stat(fc.Src); err != nil {
			return nil, fmt.Errorf("source %s: %w", fc.Src, err)
		}
		if err := os.Symlink(fc.Src, fc.Dst); err != nil {
			return nil, fmt.Errorf("symlink %s -> %s: %w", fc.Src, fc.Dst, err)
		}
		return func() error { return os.Remove(fc.Dst) }, nil
	}

	src, err := os.Open(fc.Src)
	if err != nil {
		return nil, fmt.Errorf("open source %s: %w", fc.Src, err)
	}
	defer func() { _ = src.Close() }()

	flags := os.O_CREATE | os.O_WRONLY
	if fc.Exclusive {
		flags |= os.O_EXCL
	} else {
		flags |= os.O_TRUNC
	}
	mode := fc.Mode
	if mode == 0 {
		mode = 0o600
	}
	dst, err := os.OpenFile(fc.Dst, flags, mode)
	if err != nil {
		return nil, fmt.Errorf("create destination %s: %w", fc.Dst, err)
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(fc.Dst)
		return nil, fmt.Errorf("copy %s -> %s: %w", fc.Src, fc.Dst, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(fc.Dst)
		return nil, fmt.Errorf("close destination %s: %w", fc.Dst, closeErr)
	}
	return func() error { return os.Remove(fc.Dst) }, nil
}
