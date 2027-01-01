package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sakshamcozykun/kamui/internal/fmhy"
)

func setupSearchTest(t *testing.T, handler http.HandlerFunc) (cacheRoot string, now *time.Time, server *httptest.Server) {
	t.Helper()
	_, cacheRoot = setConfigTestDirs(t)

	current := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	now = &current

	oldNow := searchNow
	oldLoader := loadVideoSources
	oldSection, oldRefresh := searchSection, searchRefresh
	oldWorkers, oldTimeout := searchWorkers, searchTimeout
	oldLimit, oldMax := searchLimit, searchMax
	oldDebug, oldJSON := searchDebug, searchJSON
	t.Cleanup(func() {
		searchNow = oldNow
		loadVideoSources = oldLoader
		searchSection, searchRefresh = oldSection, oldRefresh
		searchWorkers, searchTimeout = oldWorkers, oldTimeout
		searchLimit, searchMax = oldLimit, oldMax
		searchDebug, searchJSON = oldDebug, oldJSON
	})

	searchNow = func() time.Time { return *now }
	searchSection, searchRefresh = "", false
	searchWorkers, searchTimeout = 4, 2*time.Second
	searchLimit, searchMax = 25, 0
	searchDebug, searchJSON = false, false

	server = httptest.NewServer(handler)
	t.Cleanup(server.Close)
	loadVideoSources = func() ([]fmhy.Source, error) {
		return []fmhy.Source{{Name: "FakeSite", URL: server.URL + "/", Starred: true, Path: []string{"Streaming"}}}, nil
	}
	return cacheRoot, now, server
}

func TestSearchCachesNormalizedQueriesAndExpiresAfterTTL(t *testing.T) {
	var searchHits atomic.Int32
	_, now, _ := setupSearchTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searchHits.Add(1)
			fmt.Fprint(w, `<html><body><a href="/movie/dune-2">Dune: Part Two (2024)</a></body></html>`)
			return
		}
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	})

	// First search hits the live site and populates the cache.
	stdout1, _, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune:", "Part", "Two"})
	})
	if err != nil {
		t.Fatalf("first search: %v", err)
	}
	if !strings.Contains(stdout1, "Dune: Part Two (2024)") {
		t.Fatalf("unexpected first search output: %q", stdout1)
	}
	if got := searchHits.Load(); got != 1 {
		t.Fatalf("searchHits after first run = %d, want 1", got)
	}

	// Repeat lookup 3 minutes later with a punctuation/case variant uses the cache.
	*now = now.Add(3 * time.Minute)
	start := time.Now()
	stdout2, stderr2, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"dune part 2!"})
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("cached search: %v", err)
	}
	if elapsed >= time.Second {
		t.Fatalf("cached search took %v, want < 1s", elapsed)
	}
	if got := searchHits.Load(); got != 1 {
		t.Fatalf("cached search hit network (%d total hits, want 1)", got)
	}
	if stdout2 != stdout1 {
		t.Fatalf("cached stdout mismatch:\ngot:  %q\nwant: %q", stdout2, stdout1)
	}
	if !strings.Contains(stderr2, "using cached results from 3 minutes ago") {
		t.Fatalf("stderr = %q, want %q", stderr2, "using cached results from 3 minutes ago")
	}

	// --json on a cached query still prints valid JSON on stdout.
	searchJSON = true
	stdoutJSON, stderrJSON, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune Part Two"})
	})
	if err != nil {
		t.Fatalf("cached json search: %v", err)
	}
	if got := searchHits.Load(); got != 1 {
		t.Fatalf("json cached search hit network (%d total hits, want 1)", got)
	}
	if !strings.Contains(stdoutJSON, `"Title": "Dune: Part Two (2024)"`) {
		t.Fatalf("unexpected JSON stdout: %q", stdoutJSON)
	}
	if !strings.Contains(stderrJSON, "using cached results from 3 minutes ago") {
		t.Fatalf("stderr missing cache message: %q", stderrJSON)
	}
	searchJSON = false

	// Advance past the 10-minute TTL; the next lookup searches live again.
	*now = now.Add(8 * time.Minute)
	_, stderr3, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune: Part Two"})
	})
	if err != nil {
		t.Fatalf("expired search: %v", err)
	}
	if got := searchHits.Load(); got != 2 {
		t.Fatalf("searchHits after TTL = %d, want 2", got)
	}
	if strings.Contains(stderr3, "using cached results") {
		t.Fatalf("expired search reported cache hit: %q", stderr3)
	}
}

func TestSearchRefreshBypassesAndRewritesCache(t *testing.T) {
	var searchHits atomic.Int32
	var version atomic.Int32
	version.Store(1)

	_, now, _ := setupSearchTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searchHits.Add(1)
			if version.Load() == 1 {
				fmt.Fprint(w, `<html><body><a href="/movie/dune-v1">Dune (2021)</a></body></html>`)
			} else {
				fmt.Fprint(w, `<html><body><a href="/movie/dune-v2">Dune (2021)</a></body></html>`)
			}
			return
		}
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	})

	stdout1, _, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune"})
	})
	if err != nil || !strings.Contains(stdout1, "/movie/dune-v1") {
		t.Fatalf("initial search failed: err=%v out=%q", err, stdout1)
	}

	version.Store(2)
	*now = now.Add(2 * time.Minute)
	searchRefresh = true
	stdout2, stderr2, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune"})
	})
	if err != nil {
		t.Fatalf("refresh search: %v", err)
	}
	if got := searchHits.Load(); got != 2 {
		t.Fatalf("searchHits after --refresh = %d, want 2", got)
	}
	if !strings.Contains(stdout2, "/movie/dune-v2") {
		t.Fatalf("refresh did not return new result: %q", stdout2)
	}
	if strings.Contains(stderr2, "using cached results") {
		t.Fatalf("--refresh should bypass cache, got stderr: %q", stderr2)
	}

	// Subsequent lookup uses the rewritten cache entry.
	searchRefresh = false
	*now = now.Add(time.Minute)
	stdout3, stderr3, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"dune!"})
	})
	if err != nil {
		t.Fatalf("post-refresh cached search: %v", err)
	}
	if got := searchHits.Load(); got != 2 {
		t.Fatalf("post-refresh lookup should hit cache, searchHits = %d", got)
	}
	if !strings.Contains(stdout3, "/movie/dune-v2") {
		t.Fatalf("post-refresh cache did not hold rewritten result: %q", stdout3)
	}
	if !strings.Contains(stderr3, "using cached results from 1 minute ago") {
		t.Fatalf("stderr = %q, want 1 minute ago message", stderr3)
	}
}

func TestSearchInvalidatedByCatalogueRefresh(t *testing.T) {
	var searchHits atomic.Int32
	cacheRoot, now, server := setupSearchTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searchHits.Add(1)
			fmt.Fprint(w, `<html><body><a href="/movie/dune">Dune (2021)</a></body></html>`)
			return
		}
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	})

	videoPath := filepath.Join(cacheRoot, "fmhy", fmhy.DocVideo)
	if err := os.MkdirAll(filepath.Dir(videoPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(videoPath, []byte("- [FakeSite]("+server.URL+"/)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune"})
	}); err != nil {
		t.Fatalf("initial search: %v", err)
	}
	if got := searchHits.Load(); got != 1 {
		t.Fatalf("searchHits = %d, want 1", got)
	}

	// Updating the cached wiki file invalidates cached searches.
	*now = now.Add(time.Minute)
	if err := os.WriteFile(videoPath, []byte("- [FakeSite]("+server.URL+"/)\n- [Other](https://other.example/)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Second)
	if err := os.Chtimes(videoPath, future, future); err != nil {
		t.Fatal(err)
	}

	if _, _, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune"})
	}); err != nil {
		t.Fatalf("search after wiki refresh: %v", err)
	}
	if got := searchHits.Load(); got != 2 {
		t.Fatalf("searchHits after wiki catalogue update = %d, want 2", got)
	}

	// Refreshing the probe snapshot also invalidates cached searches.
	*now = now.Add(time.Minute)
	sources, _ := loadVideoSources()
	if _, _, err := probeSources(sources, true, 2, 2*time.Second); err != nil {
		t.Fatalf("probeSources: %v", err)
	}
	if _, _, err := captureOutput(t, func() error {
		return runSearch(nil, []string{"Dune"})
	}); err != nil {
		t.Fatalf("search after probe refresh: %v", err)
	}
	if got := searchHits.Load(); got != 3 {
		t.Fatalf("searchHits after probe refresh = %d, want 3", got)
	}
}

func TestSearchDoesNotCacheEmptyResults(t *testing.T) {
	var searchHits atomic.Int32
	_, _, _ = setupSearchTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search" {
			searchHits.Add(1)
			fmt.Fprint(w, `<html><body>no matches</body></html>`)
			return
		}
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	})

	for i := 0; i < 2; i++ {
		_, _, err := captureOutput(t, func() error {
			return runSearch(nil, []string{"Nonexistent Title"})
		})
		if err == nil {
			t.Fatal("expected error when no results match")
		}
	}
	if got := searchHits.Load(); got < 2 {
		t.Fatalf("empty results should not be cached; searchHits = %d", got)
	}
}
