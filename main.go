package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"linkcheck/internal/crawler"
	"linkcheck/internal/fetcher"
	"linkcheck/internal/model"
	"linkcheck/internal/report"
)

func main() {
	var (
		urls     multiFlag
		workers  int
		depth    int
		sameHost bool
		jsonOut  string
		timeout  time.Duration
		retries  int
		backoff  time.Duration
		verbose  bool
	)

	flag.Var(&urls, "url", "стартовый адрес (можно указывать несколько раз)")
	flag.IntVar(&workers, "workers", 8, "сколько страниц проверять одновременно")
	flag.IntVar(&depth, "depth", 2, "глубина обхода от стартовых ссылок")
	flag.BoolVar(&sameHost, "same-host", true, "не уходить на другие домены")
	flag.StringVar(&jsonOut, "json", "", "файл для полного отчёта в JSON")
	flag.DurationVar(&timeout, "timeout", 3*time.Minute, "общий лимит на весь прогон")
	flag.IntVar(&retries, "retries", 2, "повторов при сетевой ошибке или 5xx")
	flag.DurationVar(&backoff, "backoff", 400*time.Millisecond, "базовая задержка между повторами")
	flag.BoolVar(&verbose, "v", false, "печатать каждую ссылку по мере обработки")
	flag.Parse()

	if len(urls) == 0 {
		fmt.Fprintln(os.Stderr, "нужен хотя бы один -url")
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	f := fetcher.New("linkcheck/1.0 (+go-learn)", retries, backoff)
	c := crawler.New(crawler.Options{
		Concurrency: workers,
		MaxDepth:    depth,
		SameHost:    sameHost,
	}, f, func(r model.Result) {
		if verbose {
			fmt.Println(report.Line(r))
		}
	})

	started := time.Now()

	runDone := make(chan error, 1)
	go func() { runDone <- c.Run(runCtx, urls) }()

	results := collect(c.Results())
	runErr := <-runDone
	summary := report.Count(results, time.Since(started))

	if err := summary.Text(os.Stdout, results); err != nil {
		exit(err)
	}
	if jsonOut != "" {
		if err := summary.JSON(jsonOut, results); err != nil {
			exit(err)
		}
		fmt.Printf("\nОтчёт записан в %s\n", jsonOut)
	}

	switch {
	case errors.Is(runErr, context.DeadlineExceeded):
		fmt.Fprintln(os.Stderr, "\nУпёрся в общий таймаут - часть ссылок осталась непроверенной.")
		os.Exit(3)
	case runErr != nil:
		fmt.Fprintln(os.Stderr, "\nОстановлено пользователем.")
		os.Exit(130)
	case summary.Broken+summary.Errors > 0:
		os.Exit(1)
	}
}

func collect(res <-chan model.Result) []model.Result {
	out := make([]model.Result, 0, 64)
	for r := range res {
		out = append(out, r)
	}
	return out
}

func exit(err error) {
	fmt.Fprintln(os.Stderr, "ошибка:", err)
	os.Exit(2)
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ", ") }

func (m *multiFlag) Set(v string) error {
	if v == "" {
		return errors.New("пустой адрес")
	}
	*m = append(*m, v)
	return nil
}
