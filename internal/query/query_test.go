package query

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/provider"
)

func TestReadPipedContext(t *testing.T) {
	text, truncated, err := ReadPipedContext(strings.NewReader("hello"), 10)
	if err != nil || text != "hello" || truncated {
		t.Errorf("short input = (%q, %v, %v)", text, truncated, err)
	}

	text, truncated, err = ReadPipedContext(strings.NewReader("0123456789abc"), 10)
	if err != nil || text != "0123456789" || !truncated {
		t.Errorf("long input = (%q, %v, %v)", text, truncated, err)
	}
}

func TestAppendPipedContext(t *testing.T) {
	if got := AppendPipedContext("q", "  \n", false); got != "q" {
		t.Errorf("blank context should be ignored, got %q", got)
	}
	got := AppendPipedContext("fix this", "error: boom\n", true)
	if !strings.Contains(got, "fix this") || !strings.Contains(got, "error: boom") || !strings.Contains(got, "[context truncated]") {
		t.Errorf("appendPipedContext() = %q", got)
	}
}

// streamingMock records whether the streaming path was used.
type streamingMock struct {
	err      error
	streamed bool
}

func (m *streamingMock) Query(_ context.Context, _, _ string) (string, error) {
	return "echo hi\nPrints hi", m.err
}

func (m *streamingMock) QueryStream(_ context.Context, _, _ string, onChunk func(string)) (string, error) {
	m.streamed = true
	onChunk("echo hi\n")
	onChunk("Prints hi")
	return "echo hi\nPrints hi", m.err
}

func TestRunQueryStreamingUsesStreamingProvider(t *testing.T) {
	mock := &streamingMock{}
	var chunks []string
	resp, err := RunStreaming(context.Background(), config.Config{Platform: "linux"}, mock, "say hi", false,
		func(s string) { chunks = append(chunks, s) })
	if err != nil {
		t.Fatal(err)
	}
	if !mock.streamed || len(chunks) != 2 {
		t.Errorf("streaming path not used: streamed=%v chunks=%v", mock.streamed, chunks)
	}
	if resp.Command != "echo hi" {
		t.Errorf("Command = %q, want echo hi", resp.Command)
	}
}

// Test provider creation with mock
type mockProvider struct {
	responses []string
	index     int
}

func (m *mockProvider) Query(ctx context.Context, query, platform string, examples bool) (string, error) {
	if m.index >= len(m.responses) {
		return "", fmt.Errorf("no more mock responses")
	}
	resp := m.responses[m.index]
	m.index++
	return resp, nil
}

func TestProviderQuery(t *testing.T) {
	mock := &mockProvider{
		responses: []string{"ls -la\nList all files including hidden"},
	}

	ctx := context.Background()
	resp, err := mock.Query(ctx, "list files", "darwin", false)
	if err != nil {
		t.Fatalf("Query() error = %v", err)
	}

	if resp != "ls -la\nList all files including hidden" {
		t.Errorf("Query() = %v, want ls -la\\nList all files including hidden", resp)
	}
}

// blockingMockProvider waits for the context to be cancelled and returns the
// context error. Lets us exercise the cancellation contract without hitting
// a real API.
type blockingMockProvider struct{}

// Compile-time assertion: blockingMockProvider must satisfy the Provider
// interface so this test actually tracks the real contract.
var _ provider.Provider = (*blockingMockProvider)(nil)

func (m *blockingMockProvider) Query(ctx context.Context, systemPrompt, userQuery string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

// TestProviderRespectsContextCancellation verifies the provider-layer contract:
// when the caller's context deadline elapses, a Provider.Query implementation
// must return context.DeadlineExceeded (or honor ctx.Err() generally).
//
// NOTE: this is a contract test for Provider implementations; it does NOT
// assert that the app imposes a request-level timeout on live provider calls.
// Adding a configurable timeout in runQuery is tracked separately.
func TestProviderRespectsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()

	mock := &blockingMockProvider{}

	_, err := mock.Query(ctx, "system prompt", "test query")
	if err == nil {
		t.Fatal("expected context error, got nil")
	}
	if err != context.DeadlineExceeded {
		t.Fatalf("expected %v, got %v", context.DeadlineExceeded, err)
	}
}

// TestRunQueryTimeout verifies that runQueryWithProvider returns a friendly error
// message when the provider call exceeds config.RequestTimeout.
func TestRunQueryTimeout(t *testing.T) {
	tempDir := t.TempDir()

	cfg := config.Config{
		RequestTimeout: 5 * time.Millisecond,
		Platform:       "linux",
		HistoryFile:    filepath.Join(tempDir, "history.log"),
	}

	_, err := runQueryWithProvider(cfg, &blockingMockProvider{}, "list files", false)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("expected friendly timeout message, got: %v", err)
	}
	if !strings.Contains(err.Error(), "HOWTFDOI_REQUEST_TIMEOUT") {
		t.Errorf("expected HOWTFDOI_REQUEST_TIMEOUT hint in error, got: %v", err)
	}
}

// TestRunQueryNoTimeoutWhenNegative verifies that a negative RequestTimeout
// disables the deadline, allowing the provider to run without a hard limit.
func TestRunQueryNoTimeoutWhenNegative(t *testing.T) {
	tempDir := t.TempDir()

	// Use a provider that immediately returns (not blocking), just to confirm
	// runQueryWithProvider succeeds when RequestTimeout < 0.
	immediate := &immediateProvider{resp: "echo hello\nPrints hello"}
	cfg := config.Config{
		RequestTimeout: -1,
		Platform:       "linux",
		HistoryFile:    filepath.Join(tempDir, "history.log"),
	}

	resp, err := runQueryWithProvider(cfg, immediate, "print hello", false)
	if err != nil {
		t.Fatalf("unexpected error with negative timeout: %v", err)
	}
	if resp.Command != "echo hello" {
		t.Errorf("expected command 'echo hello', got %q", resp.Command)
	}
}

// immediateProvider returns a fixed response without blocking.
type immediateProvider struct{ resp string }

func (p *immediateProvider) Query(_ context.Context, _, _ string) (string, error) {
	return p.resp, nil
}

// Benchmark provider comparison
func BenchmarkProviderComparison(b *testing.B) {
	// Note: This is a mock benchmark since we can't actually call APIs in tests
	// In a real benchmark, you'd use a test server or record/replay

	providers := map[string]*mockProvider{
		"anthropic": {
			responses: []string{"ls -la\nList all files including hidden"},
		},
		"openai": {
			responses: []string{"ls -la\nList all files including hidden"},
		},
		"lmstudio": {
			responses: []string{"ls -la\nList all files including hidden"},
		},
	}

	ctx := context.Background()

	for name, provider := range providers {
		b.Run(name, func(b *testing.B) {
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				provider.index = 0 // Reset for each iteration
				_, _ = provider.Query(ctx, "list files", "darwin", false)
			}
		})
	}
}
