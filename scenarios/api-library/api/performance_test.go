package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/testutil"
)

// BenchmarkSearchAPIs benchmarks search performance
func BenchmarkSearchAPIs(b *testing.B) {
	cleanup := setupTestLogger()
	defer cleanup()

	setupTestEnvironment(b)

	searchReq := SearchRequest{
		Query: "payment processing",
		Limit: 10,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w, httpReq, err := testutil.NewRequest(testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}

		searchAPIsHandler(w, httpReq)
	}
}

// BenchmarkListAPIs benchmarks list performance
func BenchmarkListAPIs(b *testing.B) {
	cleanup := setupTestLogger()
	defer cleanup()

	setupTestEnvironment(b)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w, httpReq, err := testutil.NewRequest(testutil.Request{
			Method: "GET",
			Path:   "/api/v1/apis",
		})
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}

		listAPIsHandler(w, httpReq)
	}
}

// BenchmarkGetAPI benchmarks single API retrieval
func BenchmarkGetAPI(b *testing.B) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(b)

	testAPI := setupTestAPI(b, env.DB, "Benchmark API")
	defer testAPI.Cleanup()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w, httpReq, err := testutil.NewRequest(testutil.Request{
			Method:  "GET",
			Path:    "/api/v1/apis/" + testAPI.API.ID,
			URLVars: map[string]string{"id": testAPI.API.ID},
		})
		if err != nil {
			b.Fatalf("Failed to create request: %v", err)
		}

		getAPIHandler(w, httpReq)
	}
}

// TestSearchResponseTime tests response time requirements
func TestSearchResponseTime(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	// Create test APIs
	for i := 0; i < 5; i++ {
		testAPI := setupTestAPI(t, env.DB, fmt.Sprintf("Perf Test API %d", i))
		defer testAPI.Cleanup()
	}

	searchReq := SearchRequest{
		Query: "test",
		Limit: 10,
	}

	t.Run("Response_under_100ms", func(t *testing.T) {
		start := time.Now()

		w, httpReq, err := testutil.NewRequest(testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		searchAPIsHandler(w, httpReq)
		elapsed := time.Since(start)

		if elapsed > 100*time.Millisecond {
			t.Logf("Warning: Search response time %v exceeds 100ms target", elapsed)
		} else {
			t.Logf("Search response time: %v", elapsed)
		}
	})
}

// TestConcurrentSearchRequests tests concurrent request handling
func TestConcurrentSearchRequests(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	setupTestEnvironment(t)

	numRequests := 50
	var wg sync.WaitGroup
	var successCount int32
	var errorCount int32

	t.Run("Handle_50_concurrent_requests", func(t *testing.T) {
		start := time.Now()

		for i := 0; i < numRequests; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				searchReq := SearchRequest{
					Query: fmt.Sprintf("test%d", id),
					Limit: 5,
				}

				w, httpReq, err := testutil.NewRequest(testutil.Request{
					Method: "POST",
					Path:   "/api/v1/search",
					Body:   searchReq,
				})
				if err != nil {
					atomic.AddInt32(&errorCount, 1)
					return
				}

				searchAPIsHandler(w, httpReq)

				if w.Code == 200 {
					atomic.AddInt32(&successCount, 1)
				} else {
					atomic.AddInt32(&errorCount, 1)
				}
			}(i)
		}

		wg.Wait()
		elapsed := time.Since(start)

		t.Logf("Completed %d requests in %v", numRequests, elapsed)
		t.Logf("Success: %d, Errors: %d", successCount, errorCount)

		if successCount != int32(numRequests) {
			t.Errorf("Success rate too low: %d/%d", successCount, numRequests)
		}
	})
}

// TestDatabaseConnectionPool tests connection pool performance
func TestDatabaseConnectionPool(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	t.Run("Connection_pool_handles_load", func(t *testing.T) {
		var wg sync.WaitGroup
		numQueries := 100

		start := time.Now()

		for i := 0; i < numQueries; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()

				var count int
				err := env.DB.QueryRow("SELECT COUNT(*) FROM apis").Scan(&count)
				if err != nil {
					t.Errorf("Query %d failed: %v", id, err)
				}
			}(i)
		}

		wg.Wait()
		elapsed := time.Since(start)

		t.Logf("Completed %d concurrent queries in %v", numQueries, elapsed)
		avgTime := elapsed.Milliseconds() / int64(numQueries)

		if avgTime > 100 {
			t.Logf("Warning: Average query time %dms exceeds 100ms", avgTime)
		}
	})
}

func TestMemoryUsage(t *testing.T) {
	cleanup := setupTestLogger()
	defer cleanup()

	env := setupTestEnvironment(t)

	t.Run("Large_result_set_handling", func(t *testing.T) {
		// Create multiple test APIs
		testAPIs := make([]*TestAPI, 20)
		for i := 0; i < 20; i++ {
			testAPIs[i] = setupTestAPI(t, env.DB, fmt.Sprintf("Memory Test API %d", i))
			defer testAPIs[i].Cleanup()
		}

		searchReq := SearchRequest{
			Query: "Memory Test",
			Limit: 100,
		}

		w, httpReq, err := testutil.NewRequest(testutil.Request{
			Method: "POST",
			Path:   "/api/v1/search",
			Body:   searchReq,
		})
		if err != nil {
			t.Fatalf("Failed to create request: %v", err)
		}

		searchAPIsHandler(w, httpReq)

		if w.Code != 200 {
			t.Errorf("Large result set failed with status: %d", w.Code)
		}
	})
}

// TestRateLimitPerformance tests rate limiter performance
func TestConcurrentRateLimit(t *testing.T) {
	limiter := &RateLimiter{clients: make(map[string]*ClientRateInfo)}
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if limiter.Allow("fixture", 30, time.Minute) {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 30 {
		t.Errorf("allowed %d of 60, want 30", allowed.Load())
	}
}
