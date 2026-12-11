// Package validate reads YAML source packs and JSON/JSONL records, runs the
// package validators and returns file-level problems. It never writes a file,
// opens a network connection or changes a store.
package validate

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	chainrecord "github.com/astr4liteEx/chainkit/record"

	"github.com/astr4liteEx/sources/internal/pack"
	"github.com/astr4liteEx/sources/internal/records"
)

// Problem is one finding with the file it came from.
type Problem struct {
	File    string
	Line    int
	Field   string
	Rule    string
	Level   string
	Message string
}

// Result is one input's findings. Forward holds upstream problem records that
// a checker passes through unchanged (chainkit protocol P3.3).
type Result struct {
	Packs    int
	Records  int
	Forward  [][]byte
	Problems []Problem
}

// Check validates one input. The path is used only for messages; data is the
// complete file or stream.
func Check(path string, data []byte) Result {
	var res Result
	if looksLikeRecords(path, data) {
		res.Records, res.Forward, res.Problems = checkRecords(path, data)
		return res
	}
	res.Packs = 1
	var problems []pack.Problem
	if path != "-" {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			_, problems = pack.ValidateFile(path)
		} else {
			_, problems = pack.Validate(data)
		}
	} else {
		_, problems = pack.Validate(data)
	}
	for _, p := range problems {
		res.Problems = append(res.Problems, Problem{File: path, Field: p.Field, Rule: p.Rule, Level: p.Level, Message: p.Message})
	}
	return res
}

func looksLikeRecords(path string, data []byte) bool {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"):
		return false
	case strings.HasSuffix(lower, ".jsonl"), strings.HasSuffix(lower, ".jsonlines"):
		return true
	case strings.HasSuffix(lower, ".json"):
		return jsonHasKind(data)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return jsonHasKind(trimmed)
	}
	return false
}

func jsonHasKind(data []byte) bool {
	var object map[string]jsontext.Value
	if err := json.Unmarshal(data, &object); err == nil {
		_, ok := object["kind"]
		return ok
	}
	// A JSON Lines file is one object per line; read the first object.
	line, _, _ := bytes.Cut(bytes.TrimSpace(data), []byte("\n"))
	if err := json.Unmarshal(line, &object); err != nil {
		return false
	}
	_, ok := object["kind"]
	return ok
}

func checkRecords(path string, data []byte) (int, [][]byte, []Problem) {
	data = compactSingleObject(data)
	var forward [][]byte
	var problems []Problem
	stream := records.NewStream()
	count := 0
	seen := 0
	for rec, err := range chainrecord.Records(bytes.NewReader(data)) {
		if err != nil {
			problems = append(problems, Problem{File: path, Line: rec.Line, Rule: "input", Level: records.LevelError, Message: err.Error()})
			continue
		}
		seen++
		if rec.Kind == chainrecord.KindProblem {
			forward = append(forward, append([]byte(nil), rec.Raw...))
			continue
		}
		count++
		value, decodeProblems := records.Decode(rec)
		for _, p := range decodeProblems {
			problems = append(problems, toProblem(path, p))
		}
		if value == nil {
			continue
		}
		for _, p := range records.Validate(value) {
			problems = append(problems, toProblem(path, p))
		}
		for _, p := range stream.Add(value, rec.Line) {
			problems = append(problems, toProblem(path, p))
		}
	}
	for _, p := range stream.Finish() {
		problems = append(problems, toProblem(path, p))
	}
	if seen == 0 {
		problems = append(problems, Problem{File: path, Rule: "input.empty", Level: records.LevelError, Message: "contains no records"})
	}
	return count, forward, problems
}

// compactSingleObject turns a pretty-printed one-object JSON file into one
// JSONL line. A real JSONL stream with more than one value is left alone so
// the line reader reports its own line numbers.
func compactSingleObject(data []byte) []byte {
	var object map[string]jsontext.Value
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return data
	}
	line, err := json.Marshal(object, json.Deterministic(true))
	if err != nil {
		return data
	}
	return append(line, '\n')
}

func toProblem(path string, p records.Problem) Problem {
	message := p.Message
	if p.Field != "" {
		message = p.Field + ": " + message
	}
	return Problem{File: path, Line: p.Line, Field: p.Field, Rule: p.Rule, Level: p.Level, Message: message}
}

// Describe returns a short count summary for a human.
func (r Result) Describe() string {
	parts := make([]string, 0, 2)
	if r.Packs > 0 {
		parts = append(parts, fmt.Sprintf("%d pack", r.Packs))
	}
	if r.Records > 0 {
		parts = append(parts, fmt.Sprintf("%d record", r.Records))
	}
	if len(parts) == 0 {
		return "no input"
	}
	return strings.Join(parts, ", ")
}
