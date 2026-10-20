package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const defaultMaxWorkerOutput = 16 << 20

type PythonWorker struct {
	python         string
	script         string
	maxOutputBytes int
}

func NewPythonWorker(python, script string) (*PythonWorker, error) {
	if strings.TrimSpace(python) == "" || strings.TrimSpace(script) == "" {
		return nil, fmt.Errorf("%w: Python executable and worker path are required", ErrParseFailed)
	}
	return &PythonWorker{python: python, script: script, maxOutputBytes: defaultMaxWorkerOutput}, nil
}

func (w *PythonWorker) Parse(ctx context.Context, input ParseInput) (ParsedDocument, error) {
	extension := strings.ToLower(filepath.Ext(input.Filename))
	if extension != ".pdf" && extension != ".docx" {
		return ParsedDocument{}, fmt.Errorf("%w: %q", ErrUnsupportedFormat, extension)
	}
	temporaryDirectory, err := os.MkdirTemp("", "monashmate-parser-")
	if err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: create temporary directory: %v", ErrParseFailed, err)
	}
	defer os.RemoveAll(temporaryDirectory)
	inputPath := filepath.Join(temporaryDirectory, "input"+extension)
	if err := os.WriteFile(inputPath, input.Content, 0o600); err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: write temporary input: %v", ErrParseFailed, err)
	}

	stdout := &limitedBuffer{limit: w.maxOutputBytes}
	stderr := &limitedBuffer{limit: 64 << 10}
	command := exec.CommandContext(ctx, w.python, w.script,
		"--input", inputPath, "--format", strings.TrimPrefix(extension, "."), "--filename", input.Filename)
	command.Stdout = stdout
	command.Stderr = stderr
	err = command.Run()
	if ctx.Err() != nil {
		return ParsedDocument{}, fmt.Errorf("%w: %v", ErrParseTimeout, ctx.Err())
	}
	if errors.Is(stdout.err, ErrOutputLimit) || errors.Is(stderr.err, ErrOutputLimit) {
		return ParsedDocument{}, ErrOutputLimit
	}
	if err != nil {
		return ParsedDocument{}, classifyWorkerError(stderr.String(), err)
	}
	var document ParsedDocument
	decoder := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return ParsedDocument{}, fmt.Errorf("%w: decode worker JSON: %v", ErrParseFailed, err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return ParsedDocument{}, err
	}
	return document, nil
}

func classifyWorkerError(message string, cause error) error {
	message = strings.TrimSpace(message)
	switch {
	case strings.HasPrefix(message, "UNSUPPORTED_FORMAT:"):
		return fmt.Errorf("%w: %s", ErrUnsupportedFormat, strings.TrimSpace(strings.TrimPrefix(message, "UNSUPPORTED_FORMAT:")))
	case strings.HasPrefix(message, "CORRUPTED_DOCUMENT:"):
		return fmt.Errorf("%w: %s", ErrCorruptedDocument, strings.TrimSpace(strings.TrimPrefix(message, "CORRUPTED_DOCUMENT:")))
	case strings.HasPrefix(message, "EMPTY_DOCUMENT:"):
		return fmt.Errorf("%w: %s", ErrEmptyDocument, strings.TrimSpace(strings.TrimPrefix(message, "EMPTY_DOCUMENT:")))
	default:
		if message == "" {
			message = cause.Error()
		}
		return fmt.Errorf("%w: %s", ErrParseFailed, message)
	}
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: worker emitted trailing JSON", ErrParseFailed)
	}
	return nil
}

type limitedBuffer struct {
	buffer bytes.Buffer
	limit  int
	err    error
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	if b.buffer.Len()+len(value) > b.limit {
		remaining := b.limit - b.buffer.Len()
		if remaining > 0 {
			_, _ = b.buffer.Write(value[:remaining])
		}
		b.err = ErrOutputLimit
		return len(value), ErrOutputLimit
	}
	return b.buffer.Write(value)
}

func (b *limitedBuffer) Bytes() []byte  { return b.buffer.Bytes() }
func (b *limitedBuffer) String() string { return b.buffer.String() }

var _ Parser = (*PythonWorker)(nil)
