package crawler

import (
	"context"
	"net/url"
	"strings"
	"sync"

	"linkcheck/internal/fetcher"
	"linkcheck/internal/model"
)

type Options struct {
	Concurrency int
	MaxDepth    int
	SameHost    bool
}

type Crawler struct {
	opts     Options
	fetcher  *fetcher.Fetcher
	seen     map[string]bool
	seenMu   sync.Mutex
	results  chan model.Result
	notify   chan struct{}
	pending  []model.Result
	pendMu   sync.Mutex
	wg       sync.WaitGroup
	hostOf   map[string]string
	hostMu   sync.RWMutex
	onResult func(model.Result)
}

func New(opts Options, f *fetcher.Fetcher, onResult func(model.Result)) *Crawler {
	if opts.Concurrency < 1 {
		opts.Concurrency = 1
	}
	return &Crawler{
		opts:     opts,
		fetcher:  f,
		seen:     make(map[string]bool),
		hostOf:   make(map[string]string),
		results:  make(chan model.Result),
		notify:   make(chan struct{}, 1),
		onResult: onResult,
	}
}

func (c *Crawler) Results() <-chan model.Result { return c.results }

// блок до конца обхода
func (c *Crawler) Run(ctx context.Context, start []string) error {
	q := newQueue()

	go func() {
		<-ctx.Done()
		q.wake()
	}()

	for _, u := range start {
		if ctx.Err() != nil {
			break
		}
		if norm := normalize(u); norm != "" {
			q.push(job{URL: norm})
		}
	}

	c.wg.Add(c.opts.Concurrency)
	for i := 0; i < c.opts.Concurrency; i++ {
		go c.worker(ctx, q)
	}

	done := make(chan struct{})
	go c.forward(ctx, done)

	c.wg.Wait()
	close(done)
	return ctx.Err()
}

func (c *Crawler) forward(ctx context.Context, done chan struct{}) {
	defer close(c.results)

	for {
		select {
		case <-c.notify:
			c.flush(ctx)
		case <-done:
			c.flush(ctx)
			return
		}
	}
}

func (c *Crawler) flush(ctx context.Context) {
	for _, res := range c.takePending() {
		select {
		case c.results <- res:
		case <-ctx.Done():
			return
		}
	}
}

func (c *Crawler) takePending() []model.Result {
	c.pendMu.Lock()
	defer c.pendMu.Unlock()

	out := c.pending
	c.pending = nil
	return out
}

func (c *Crawler) worker(ctx context.Context, q *queue) {
	defer c.wg.Done()

	for {
		j, ok := q.take(ctx)
		if !ok {
			return
		}

		res, links := c.check(ctx, j)
		c.emit(res)

		if res.Status != model.StatusSkipped && c.followable(res) {
			c.enqueueChildren(q, res.URL, res.Depth, links)
		}

		if q.finish() {
			q.drain()
			return
		}
	}
}

func (c *Crawler) check(ctx context.Context, j job) (model.Result, []string) {
	base := model.Result{URL: j.URL, Depth: j.Depth}

	if !c.markSeen(j.URL) {
		base.Status = model.StatusSkipped
		base.Message = "уже проверяли"
		return base, nil
	}

	resp, links, err := c.fetcher.Get(ctx, j.URL)
	if err != nil {
		base.Status = model.StatusError
		base.Message = err.Error()
		return base, nil
	}

	base.Code = resp.Code
	base.Chain = resp.Chain
	switch {
	case resp.Code >= 200 && resp.Code < 300:
		base.Status = model.StatusOK
	case resp.Code >= 300 && resp.Code < 400:
		base.Status = model.StatusRedirect
	default:
		base.Status = model.StatusBroken
	}
	return base, links
}

func (c *Crawler) followable(res model.Result) bool {
	return res.Depth < c.opts.MaxDepth
}

func (c *Crawler) enqueueChildren(q *queue, parent string, depth int, links []string) {
	for _, link := range links {
		child := resolve(parent, link)
		if child == "" || !c.allowed(child, parent) {
			continue
		}
		q.push(job{URL: child, Depth: depth + 1})
	}
}

// pending + сигнал forward
func (c *Crawler) emit(res model.Result) {
	if c.onResult != nil {
		c.onResult(res)
	}
	c.pendMu.Lock()
	c.pending = append(c.pending, res)
	c.pendMu.Unlock()

	select {
	case c.notify <- struct{}{}:
	default:
	}
}

func (c *Crawler) markSeen(u string) bool {
	c.seenMu.Lock()
	defer c.seenMu.Unlock()

	if c.seen[u] {
		return false
	}
	c.seen[u] = true
	return true
}

func (c *Crawler) allowed(child, parent string) bool {
	if !c.opts.SameHost {
		return true
	}
	parentHost := c.cachedHost(parent)
	childHost := c.cachedHost(child)
	return parentHost == "" || childHost == parentHost
}

func (c *Crawler) cachedHost(rawURL string) string {
	c.hostMu.RLock()
	host, ok := c.hostOf[rawURL]
	c.hostMu.RUnlock()
	if ok {
		return host
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host = u.Host

	c.hostMu.Lock()
	c.hostOf[rawURL] = host
	c.hostMu.Unlock()
	return host
}

// query/fragment, mailto/tel/javascript - отбрасываются
func normalize(link string) string {
	link = strings.TrimSpace(link)
	switch {
	case link == "", strings.HasPrefix(link, "#"), strings.HasPrefix(link, "mailto:"),
		strings.HasPrefix(link, "tel:"), strings.HasPrefix(link, "javascript:"):
		return ""
	}
	if i := strings.IndexAny(link, "?#"); i > 0 {
		link = link[:i]
	}
	return link
}

// абсолютный url
func resolve(base, link string) string {
	rel := normalize(link)
	if rel == "" {
		return ""
	}
	if u, err := url.Parse(rel); err == nil && u.IsAbs() {
		return rel
	}

	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	ref, err := url.Parse(rel)
	if err != nil {
		return ""
	}
	return b.ResolveReference(ref).String()
}
