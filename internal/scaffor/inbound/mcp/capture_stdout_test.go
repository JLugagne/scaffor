package mcp

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runCaptureWithTimeout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := captureStdout(fn)
		done <- result{out: out, err: err}
	}()
	select {
	case r := <-done:
		return r.out, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("captureStdout did not return in time (possible deadlock)")
		return "", nil
	}
}

func TestCaptureStdout_LargeOutputDoesNotDeadlock(t *testing.T) {
	const size = 1 << 20 // 1 MiB, well beyond the ~64 KiB pipe buffer
	payload := strings.Repeat("a", size)

	out, err := runCaptureWithTimeout(t, func() error {
		_, werr := fmt.Fprint(os.Stdout, payload)
		return werr
	})
	require.NoError(t, err)
	assert.Len(t, out, size)
	assert.Equal(t, payload, out)
}

func TestCaptureStdout_RestoresStdoutOnNormalReturn(t *testing.T) {
	orig := os.Stdout
	out, err := runCaptureWithTimeout(t, func() error {
		_, werr := fmt.Fprint(os.Stdout, "hello")
		return werr
	})
	require.NoError(t, err)
	assert.Equal(t, "hello", out)
	assert.Equal(t, orig, os.Stdout)
}

func TestCaptureStdout_RestoresStdoutAndDoesNotDeadlockOnPanic(t *testing.T) {
	orig := os.Stdout
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			assert.Equal(t, orig, os.Stdout)
			assert.NotNil(t, recover())
		}()
		_, _ = captureStdout(func() error {
			_, _ = fmt.Fprint(os.Stdout, strings.Repeat("x", 1<<20))
			panic("boom")
		})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("captureStdout did not return in time on panic")
	}
	assert.Equal(t, orig, os.Stdout)
}

func TestCaptureStdout_ConcurrentCallsAreIsolated(t *testing.T) {
	const workers = 4
	var wg sync.WaitGroup
	outs := make([]string, workers)
	errs := make([]error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			token := fmt.Sprintf("worker-%d-%s", idx, strings.Repeat("z", 100))
			outs[idx], errs[idx] = captureStdout(func() error {
				_, werr := fmt.Fprint(os.Stdout, token)
				return werr
			})
		}(i)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent captureStdout calls did not finish in time")
	}

	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		prefix := fmt.Sprintf("worker-%d-", i)
		assert.True(t, strings.HasPrefix(outs[i], prefix), "worker %d got %q", i, outs[i])
		for j := 0; j < workers; j++ {
			if j != i && strings.Contains(outs[i], fmt.Sprintf("worker-%d-", j)) {
				assert.Failf(t, "output leak", "worker %d output contains worker %d output", i, j)
			}
		}
	}
}
