package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/lifei6671/github-downloader/internal/store"
)

type sourceClient struct {
	*http.Client
	source, expected string
}

func (c *sourceClient) DoAsset(req *http.Request, policy network.AssetPolicy) (*http.Response, string, error) {
	if policy.SHA256 != c.expected {
		return nil, c.source, errors.New("trusted digest was not passed to transport")
	}
	res, err := c.Do(req)
	return res, c.source, err
}

func TestSourceSwitchResumeStillRequiresFullDigest(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprint(corrupt), func(t *testing.T) {
			data := strings.Repeat("abcdef", 40000)
			dir := t.TempDir()
			db, err := store.Open(filepath.Join(dir, "state.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				start := 0
				body := data
				if r.Header.Get("Range") != "" {
					fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
					w.WriteHeader(206)
					if corrupt {
						body = strings.Repeat("X", len(data))
					}
				}
				fmt.Fprint(w, body[start:])
			}))
			defer server.Close()
			client := &sourceClient{Client: server.Client(), source: "official", expected: digest(data)}
			e, err := New(context.Background(), db, client)
			if err != nil {
				t.Fatal(err)
			}
			defer e.Shutdown()
			path := filepath.Join(dir, "asset.bin")
			task, err := e.Enqueue(context.Background(), Resource{URL: server.URL, Size: int64(len(data)), SHA256: client.expected}, path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			err = e.Run(ctx, task.ID, func(task Task) {
				if task.Committed > 0 {
					cancel()
				}
			})
			cancel()
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("pause: %v", err)
			}
			client.source = "gh-proxy"
			err = e.Run(context.Background(), task.ID, nil)
			if corrupt {
				if err == nil {
					t.Fatal("corrupt relay published")
				}
				if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
					t.Fatal("unverified output exists")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			completed := e.Tasks()[0]
			if completed.Source != "gh-proxy" || completed.FinalSHA256 != client.expected || completed.State != "Completed" {
				t.Fatalf("wrong provenance or digest: %+v", completed)
			}
		})
	}
}

func TestHTMLAttachmentUsesDigestInsteadOfMIMEGuess(t *testing.T) {
	const expected = "<html><body>legitimate release document</body></html>"
	for _, body := range []string{expected, "<html><body>proxy failed</body></html>"} {
		t.Run(fmt.Sprint(body == expected), func(t *testing.T) {
			e, server, path := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, body)
			})
			e.http = &sourceClient{Client: server.Client(), source: "gh-proxy", expected: digest(expected)}
			task, err := e.Enqueue(context.Background(), Resource{URL: server.URL, Size: -1, SHA256: digest(expected)}, path)
			if err != nil {
				t.Fatal(err)
			}
			err = e.Run(context.Background(), task.ID, nil)
			if body == expected {
				if err != nil || e.Tasks()[0].State != "Completed" {
					t.Fatalf("legitimate HTML rejected: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("HTML error page became a completed asset")
			}
			if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
				t.Fatal("HTML error page published")
			}
		})
	}
}

// A truncated relay stream must identify that endpoint when the engine resumes.
type failedRelayClient struct {
	t     *testing.T
	calls int
}

func (c *failedRelayClient) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New("unexpected plain request")
}
func (c *failedRelayClient) DoAsset(req *http.Request, p network.AssetPolicy) (*http.Response, string, error) {
	c.calls++
	status := 200
	source := "gh-proxy"
	header := make(http.Header)
	var body io.ReadCloser
	if c.calls == 1 {
		if p.AfterBodyFailure || p.FailedSource != "" {
			c.t.Fatal("new task inherited a stream failure")
		}
		body = io.NopCloser(io.MultiReader(strings.NewReader("abc"), readError{}))
	} else {
		if !p.AfterBodyFailure || p.FailedSource != "gh-proxy" || req.Header.Get("Range") != "bytes=3-" {
			c.t.Fatal("failed endpoint or checkpoint not propagated", p, req.Header)
		}
		status = 206
		source = "ghproxy-net"
		header.Set("Content-Range", "bytes 3-5/6")
		body = io.NopCloser(strings.NewReader("def"))
	}
	length := int64(6)
	if status == 206 {
		length = 3
	}
	return &http.Response{StatusCode: status, Header: header, Body: body, ContentLength: length, Request: req}, source, nil
}

type readError struct{}

func (readError) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func TestBodyFailureCarriesSourceAndSafeOffsetToNextEndpoint(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	client := &failedRelayClient{t: t}
	e, err := New(context.Background(), db, client)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Shutdown()
	task, err := e.Enqueue(context.Background(), Resource{URL: "https://github.com/a/b/releases/download/v1/a", Size: 6, SHA256: digest("abcdef")}, filepath.Join(dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Run(context.Background(), task.ID, nil); err != nil {
		t.Fatal(err)
	}
	task = e.Tasks()[0]
	if task.Source != "ghproxy-net" || task.FinalSHA256 != digest("abcdef") || client.calls != 2 {
		t.Fatal(task, client.calls)
	}
}
