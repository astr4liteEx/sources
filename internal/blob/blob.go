// Package blob stores raw source payloads in a content-addressed directory.
// A blob is immutable: the reference is its SHA-256, and a write is an atomic
// rename so a reader never sees a partial payload. Raw retention may remove a
// blob; it never rewrites one.
package blob

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrInvalidRef is returned for a reference that is not sha256/<64 hex>.
var ErrInvalidRef = errors.New("blob reference must be sha256/<64 lowercase hex>")

// Digest returns the lowercase SHA-256 hex of data and its reference.
func Digest(data []byte) (string, string) {
	sum := sha256.Sum256(data)
	hexDigest := hex.EncodeToString(sum[:])
	return hexDigest, "sha256/" + hexDigest
}

// ValidRef reports whether ref has the content-addressed form.
func ValidRef(ref string) bool {
	hexDigest, ok := strings.CutPrefix(ref, "sha256/")
	if !ok || len(hexDigest) != 64 {
		return false
	}
	for _, r := range hexDigest {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Path maps a valid reference to its path under root.
func Path(root, ref string) (string, error) {
	if !ValidRef(ref) {
		return "", ErrInvalidRef
	}
	hexDigest := strings.TrimPrefix(ref, "sha256/")
	return filepath.Join(root, "sha256", hexDigest), nil
}

// Writer writes content-addressed blobs under one root.
type Writer struct{ Root string }

// Put writes data and returns its digest and reference. An existing blob with
// the same bytes is left untouched.
func (w Writer) Put(data []byte) (string, string, error) {
	hexDigest, ref := Digest(data)
	path, err := Path(w.Root, ref)
	if err != nil {
		return "", "", err
	}
	if info, err := os.Stat(path); err == nil {
		if info.Mode().IsRegular() && info.Size() == int64(len(data)) {
			existing, readErr := os.ReadFile(path)
			if readErr == nil && bytes.Equal(existing, data) {
				return hexDigest, ref, nil
			}
			if readErr != nil {
				return "", "", readErr
			}
		}
		return "", "", fmt.Errorf("blob %s exists with unexpected content", ref)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return "", "", err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return "", "", err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return "", "", err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return "", "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return "", "", err
	}
	return hexDigest, ref, nil
}

// Get reads a blob and verifies its digest.
func Get(root, ref string) ([]byte, error) {
	path, err := Path(root, ref)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	hexDigest, _ := Digest(data)
	if "sha256/"+hexDigest != ref {
		return nil, fmt.Errorf("blob %s does not match its digest", ref)
	}
	return data, nil
}
