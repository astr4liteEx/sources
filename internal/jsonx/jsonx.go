// Package jsonx holds the deterministic JSON encoding used by records, pack
// hashes and fixture comparisons.
package jsonx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
)

// Marshal returns compact deterministic JSON: object members are sorted, no
// insignificant whitespace is written and the result never ends in a newline.
// The same value always has the same bytes within this tool version.
func Marshal(v any) ([]byte, error) {
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, fmt.Errorf("jsonx: empty encoding")
	}
	return b, nil
}

// Hash returns the sha256 content hash of v's deterministic JSON, prefixed
// with the algorithm as "sha256:<hex>".
func Hash(v any) (string, error) {
	b, err := Marshal(v)
	if err != nil {
		return "", err
	}
	return HashBytes(b), nil
}

// HashBytes hashes raw bytes with the same "sha256:<hex>" prefix.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// WriteLine writes v as one deterministic JSON line in one write.
func WriteLine(w io.Writer, v any) error {
	b, err := Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}

// WriteLines writes values as JSON Lines in order.
func WriteLines(w io.Writer, values ...any) error {
	for _, v := range values {
		if err := WriteLine(w, v); err != nil {
			return err
		}
	}
	return nil
}
