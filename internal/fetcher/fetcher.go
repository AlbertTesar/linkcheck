package fetcher

import (
	"context"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	maxBodySize  = 1 << 20 //1 МиБ
	maxRedirects = 6
)

var ErrTooManyRedirects = errors.New("слишком много редиректов")

// регулярка вместо html-парсера
var linkRe = regexp.MustCompile(`(?i)\b(?:href|src)\s*=\s*["']([^"' >]+)["']`)

type Fetcher struct {
	Client    *http.Client
	UserAgent string
	Retries   int
	Backoff   time.Duration
}

type Response struct {
	Code        int
	ContentType string
	Chain       []string
	Body        string
	FinalURL    string
	Elapsed     time.Duration
}

func (r *Response) IsHTMLPage() bool {
	return r.ContentType == "" || strings.Contains(r.ContentType, "text/html")
}

func New(userAgent string, retries int, backoff time.Duration) *Fetcher {
	return &Fetcher{
		//chain редиректов вручную
		Client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		UserAgent: userAgent,
		Retries:   retries,
		Backoff:   backoff,
	}
}

// resp == nil на ошибке
func (f *Fetcher) Get(ctx context.Context, rawURL string) (*Response, []string, error) {
	started := time.Now()

	var (
		resp    *Response
		lastErr error
	)

	for attempt := 0; attempt <= f.Retries; attempt++ {
		if attempt > 0 {
			//джиттер
			sleep := f.Backoff << uint(attempt-1)
			sleep += time.Duration(rand.Int63n(int64(f.Backoff)))

			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(sleep):
			}
		}

		resp, lastErr = f.getOnce(ctx, rawURL)
		if lastErr == nil && resp.Code < 500 {
			break
		}
	}

	if resp == nil {
		return nil, nil, lastErr
	}
	resp.Elapsed = time.Since(started)

	if !resp.IsHTMLPage() {
		return resp, nil, lastErr
	}
	return resp, extractLinks(resp.Body), lastErr
}

func (f *Fetcher) getOnce(ctx context.Context, rawURL string) (*Response, error) {
	chain := []string{rawURL}
	current := rawURL

	for {
		req, err := f.newRequest(ctx, current)
		if err != nil {
			return nil, err
		}

		httpResp, err := f.Client.Do(req)
		if err != nil {
			return nil, err
		}
		body, readErr := io.ReadAll(io.LimitReader(httpResp.Body, maxBodySize))
		httpResp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		loc := httpResp.Header.Get("Location")
		if loc == "" || !isRedirectCode(httpResp.StatusCode) {
			return &Response{
				Code:        httpResp.StatusCode,
				ContentType: httpResp.Header.Get("Content-Type"),
				Chain:       chain,
				Body:        string(body),
				FinalURL:    current,
			}, nil
		}

		//цикл /a -> /b -> /a
		if len(chain) > maxRedirects {
			return nil, ErrTooManyRedirects
		}

		next, err := resolveRef(current, loc)
		if err != nil {
			return nil, err
		}
		chain = append(chain, next)
		current = next
	}
}

func (f *Fetcher) newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if f.UserAgent != "" {
		req.Header.Set("User-Agent", f.UserAgent)
	}
	return req, nil
}

func isRedirectCode(code int) bool { return code >= 300 && code < 400 }

func resolveRef(base, ref string) (string, error) {
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	return baseURL.ResolveReference(refURL).String(), nil
}

func extractLinks(body string) []string {
	matches := linkRe.FindAllStringSubmatch(body, -1)
	links := make([]string, 0, len(matches))
	seen := make(map[string]bool)

	for _, m := range matches {
		link := strings.TrimSpace(m[1])
		switch {
		case link == "", seen[link], strings.HasPrefix(link, "#"),
			strings.HasPrefix(link, "mailto:"), strings.HasPrefix(link, "javascript:"):
			continue
		}
		seen[link] = true
		links = append(links, link)
	}
	return links
}
