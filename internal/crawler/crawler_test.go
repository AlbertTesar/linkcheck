package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"linkcheck/internal/fetcher"
	"linkcheck/internal/model"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body>
			<a href="/page2">вторая</a>
			<a href="/missing">битая</a>
			<img src="/logo.png">
		</body></html>`)
	})
	mux.HandleFunc("/page2", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><a href="/">назад</a></body></html>`)
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "нет такой", http.StatusNotFound)
	})
	return httptest.NewServer(mux)
}

func runAndCollect(t *testing.T, c *Crawler, start []string) []model.Result {
	t.Helper()

	done := make(chan error, 1)
	go func() { done <- c.Run(context.Background(), start) }()

	out := collectAll(c.Results())
	if err := <-done; err != nil && len(out) == 0 {
		t.Fatalf("обход не завершился: %v", err)
	}
	return out
}

func TestCrawlerFindsBrokenLink(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	c := New(Options{Concurrency: 4, MaxDepth: 1}, fetcher.New("test", 0, time.Millisecond), nil)
	results := runAndCollect(t, c, []string{srv.URL + "/"})

	if !hasURL(results, srv.URL+"/missing") {
		t.Errorf("ссылка /missing должна была быть проверена, результаты: %+v", results)
	}
	for _, r := range results {
		if r.URL == srv.URL+"/missing" && r.Code != http.StatusNotFound {
			t.Errorf("ожидали 404, получили %d", r.Code)
		}
	}
}

func TestCrawlerDoesNotLoopForever(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	done := make(chan struct{})
	go func() {
		c := New(Options{Concurrency: 2, MaxDepth: 5}, fetcher.New("test", 0, time.Millisecond), nil)
		c.Run(context.Background(), []string{srv.URL + "/"})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("обход не закончился - похоже на цикл без дедупликации")
	}
}

func TestMaxDepthStopsDeeperLinks(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	c := New(Options{Concurrency: 2, MaxDepth: 0}, fetcher.New("test", 0, time.Millisecond), nil)
	results := runAndCollect(t, c, []string{srv.URL + "/"})

	for _, r := range results {
		if r.Depth > 0 {
			t.Errorf("при depth=0 обход ушёл глубже: %+v", r)
		}
	}
}

func TestContextCancelStopsRun(t *testing.T) {
	srv := newTestServer(t)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go cancel() //мгновенная отмена

	c := New(Options{Concurrency: 1, MaxDepth: 3}, fetcher.New("test", 0, time.Millisecond), nil)
	if err := c.Run(ctx, []string{srv.URL + "/"}); err == nil {
		t.Error("ожидали ошибку отменённого контекста")
	}
}

func TestSameHostIgnoresExternalLinks(t *testing.T) {
	var externalHits int32

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<a href="/internal">внутренняя</a>`)
	})
	mux.HandleFunc("/internal", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body>ok</body></html>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ext := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&externalHits, 1)
	}))
	defer ext.Close()

	c := New(Options{Concurrency: 2, MaxDepth: 3, SameHost: true}, fetcher.New("test", 0, time.Millisecond), nil)
	results := runAndCollect(t, c, []string{srv.URL + "/?next=" + ext.URL})

	if atomic.LoadInt32(&externalHits) != 0 {
		t.Error("при same-host внешний домен не должен открываться")
	}
	if !hasURL(results, srv.URL+"/internal") {
		t.Errorf("внутренняя ссылка потерялась: %+v", results)
	}
}

func collectAll(res <-chan model.Result) []model.Result {
	out := make([]model.Result, 0, 8)
	for r := range res {
		out = append(out, r)
	}
	return out
}

func hasURL(results []model.Result, url string) bool {
	for _, r := range results {
		if r.URL == url {
			return true
		}
	}
	return false
}
