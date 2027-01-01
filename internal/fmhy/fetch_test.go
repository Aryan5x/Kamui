package fmhy

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestFetchCallsOnRefreshOnlyWhenCatalogueChanges(t *testing.T) {
	etag := `"v1"`
	body := "- [One](https://one.example/)\n"
	status := http.StatusOK
	var lastIfNoneMatch string

	client := NewClient(t.TempDir())
	client.HTTP = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			lastIfNoneMatch = r.Header.Get("If-None-Match")
			resp := &http.Response{
				StatusCode: status,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
			}
			if status == http.StatusOK {
				resp.Status = "200 OK"
				resp.Header.Set("ETag", etag)
			} else {
				resp.Status = "304 Not Modified"
				resp.Body = io.NopCloser(strings.NewReader(""))
			}
			return resp, nil
		}),
	}

	var refreshes []string
	client.OnRefresh = func(doc string) {
		refreshes = append(refreshes, doc)
	}

	// First download populates cache and triggers OnRefresh.
	got, err := client.Fetch(context.Background(), DocVideo)
	if err != nil {
		t.Fatalf("initial fetch: %v", err)
	}
	if string(got) != body {
		t.Fatalf("got %q, want %q", got, body)
	}
	if len(refreshes) != 1 || refreshes[0] != DocVideo {
		t.Fatalf("refreshes after initial fetch = %v, want [%s]", refreshes, DocVideo)
	}

	// 304 Not Modified reuses cached bytes without calling OnRefresh.
	status = http.StatusNotModified
	got, err = client.Fetch(context.Background(), DocVideo)
	if err != nil {
		t.Fatalf("304 fetch: %v", err)
	}
	if lastIfNoneMatch != `"v1"` {
		t.Errorf("If-None-Match = %q, want %q", lastIfNoneMatch, `"v1"`)
	}
	if string(got) != body {
		t.Fatalf("304 got %q, want %q", got, body)
	}
	if len(refreshes) != 1 {
		t.Fatalf("304 should not trigger OnRefresh; got %v", refreshes)
	}

	// 200 OK with identical body and ETag does not trigger OnRefresh.
	status = http.StatusOK
	if _, err := client.Fetch(context.Background(), DocVideo); err != nil {
		t.Fatalf("unchanged 200 fetch: %v", err)
	}
	if len(refreshes) != 1 {
		t.Fatalf("identical 200 should not trigger OnRefresh; got %v", refreshes)
	}

	// 200 OK with updated catalogue content triggers OnRefresh.
	etag = `"v2"`
	body = "- [One](https://one.example/)\n- [Two](https://two.example/)\n"
	got, err = client.Fetch(context.Background(), DocVideo)
	if err != nil {
		t.Fatalf("updated fetch: %v", err)
	}
	if string(got) != body {
		t.Fatalf("updated got %q, want %q", got, body)
	}
	if len(refreshes) != 2 {
		t.Fatalf("updated 200 should trigger OnRefresh; got %v", refreshes)
	}
}
