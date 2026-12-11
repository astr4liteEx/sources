// Package builtin holds the two source packs compiled into this binary. The
// packs are data; this package only loads them, assigns built-in trust
// locally and keeps them disabled until a caller explicitly enables a fetch.
package builtin

import (
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/schema"
)

//go:embed packs
var files embed.FS

// Dir is the fixture root for the embedded packs.
const Dir = "packs"

// Source is one loaded built-in pack.
type Source struct {
	ID   string
	Pack *pack.Pack
	Raw  []byte
	Dir  string
}

// IDs returns the embedded pack ids in stable order.
func IDs() ([]string, error) {
	entries, err := fs.ReadDir(files, Dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(entry.Name(), ".yaml"))
	}
	sort.Strings(ids)
	return ids, nil
}

// Load validates one embedded pack and replays its fixtures from the
// embedded filesystem. It never opens a network connection.
func Load(id string) (*Source, error) {
	if !schema.ValidID(id) {
		return nil, fmt.Errorf("unknown built-in source %q", id)
	}
	raw, err := fs.ReadFile(files, Dir+"/"+id+".yaml")
	if err != nil {
		return nil, fmt.Errorf("unknown built-in source %q", id)
	}
	p, problems := pack.Validate(raw)
	if p == nil {
		return nil, fmt.Errorf("built-in source %q is not valid: %s", id, firstProblem(problems))
	}
	problems = append(problems, pack.ReplayFS(p, files, Dir)...)
	for _, problem := range problems {
		if problem.Level == pack.LevelError {
			return nil, fmt.Errorf("built-in source %q is not valid: %s", id, problem.Message)
		}
	}
	return &Source{ID: id, Pack: p, Raw: raw, Dir: Dir}, nil
}

// ReadFile reads one embedded pack fixture path relative to Dir.
func ReadFile(name string) ([]byte, error) { return fs.ReadFile(files, Dir+"/"+name) }

func firstProblem(problems []pack.Problem) string {
	for _, problem := range problems {
		if problem.Level == pack.LevelError {
			return problem.Message
		}
	}
	return "validation failed"
}
