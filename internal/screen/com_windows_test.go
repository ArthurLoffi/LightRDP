//go:build windows && amd64

package screen

import (
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

func TestCOMWorkerRunsEveryRequestOnOneThread(t *testing.T) {
	worker, err := startCOMWorker()
	if err != nil {
		t.Fatalf("Expected COM worker, got: %v", err)
	}
	defer worker.stop()

	var mu sync.Mutex
	threads := map[uint32]bool{}
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			worker.run(func() {
				mu.Lock()
				threads[windows.GetCurrentThreadId()] = true
				mu.Unlock()
			})
		}()
	}
	wg.Wait()

	if len(threads) != 1 || !threads[worker.threadID] {
		t.Fatalf("Expected every request on thread %d, got: %v", worker.threadID, threads)
	}
}

func TestCOMWorkerStopsAfterPendingRequests(t *testing.T) {
	worker, err := startCOMWorker()
	if err != nil {
		t.Fatalf("Expected COM worker, got: %v", err)
	}
	ran := false
	worker.run(func() { ran = true })
	worker.stop()
	if !ran {
		t.Fatal("Expected the request to run before stop")
	}
	select {
	case <-worker.done:
	default:
		t.Fatal("Expected the worker goroutine to end after stop")
	}
}
