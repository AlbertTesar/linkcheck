package fetcher

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGetExtractsLinks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<a href="/one">1</a><a href='/two'>2</a><img src="/pic.png"><a href="#top">якорь</a>`)
	}))
	defer srv.Close()

	f := New("test", 0, time.Millisecond)
	resp, links, err := f.Get(context.Background(), srv.URL+"/")
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}
	if resp.Code != http.StatusOK {
		t.Errorf("ожидали 200, получили %d", resp.Code)
	}

	joined := strings.Join(links, " ")
	for _, want := range []string{"/one", "/two", "/pic.png"} {
		if !strings.Contains(joined, want) {
			t.Errorf("ссылка %q не найдена в %q", want, joined)
		}
	}
	if strings.Contains(joined, "#top") {
		t.Error("якорный #top в список ссылок попадать не должен")
	}
}

func TestGetRetriesOnServerError(t *testing.T) {
	var hits int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			http.Error(w, " temporarily", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, "<html>ok</html>")
	}))
	defer srv.Close()

	f := New("test", 3, time.Millisecond)
	resp, _, err := f.Get(context.Background(), srv.URL+"/")
	if err != nil {
		t.Fatalf("после успешного повтора ошибки быть не должно: %v", err)
	}
	if resp.Code != http.StatusOK {
		t.Errorf("ожидали 200 после ретраев, получили %d (попыток: %d)", resp.Code, hits)
	}
	if hits < 3 {
		t.Errorf("сервер дёрнулся %d раз - ретраи не сработали", hits)
	}
}

func TestGetRespectsContextCancel(t *testing.T) {
	blocked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-blocked:
		}
	}))
	defer srv.Close()
	defer close(blocked)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	f := New("test", 0, time.Millisecond)
	start := time.Now()
	if _, _, err := f.Get(ctx, srv.URL+"/"); err == nil {
		t.Fatal("ожидали ошибку из-за таймаута")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("отмена не сработала быстро: %s", elapsed)
	}
}
