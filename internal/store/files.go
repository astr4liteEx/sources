package store

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// createExclusive creates a new 0600 file and refuses to overwrite an
// existing export or backup.
func createExclusive(path string) (*os.File, error) {
	if path == "" {
		return nil, fmt.Errorf("output path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), DirMode); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, FileMode)
	if err != nil {
		return nil, err
	}
	return file, nil
}

// Backup writes a consistent copy of the SQLite store, including schema
// history, facts, matches, aliases, snapshots, pins and overrides. Raw blobs
// are content-addressed files; includeBlobs copies that tree beside the
// backup.
func (s *Store) Backup(ctx context.Context, path string, includeBlobs bool) (string, error) {
	if path == "" {
		return "", fmt.Errorf("backup path is required")
	}
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("backup target %s already exists", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), DirMode); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, FileMode); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if includeBlobs {
		dest := path + ".blobs"
		if err := copyTree(s.BlobRoot(), dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	return "", nil
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}
	if err := os.MkdirAll(dst, DirMode); err != nil {
		return err
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, DirMode)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, FileMode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}
