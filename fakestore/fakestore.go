// Package fakestore is the library behind the fakestore command line:
// the HTTP client, request shaping, and the typed data models for the
// FakeStore API (fakestoreapi.com).
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public site throws under load.
// Build your endpoint calls and JSON decoding on top of it.
package fakestore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to fakestoreapi.com. A real, honest
// User-Agent is both polite and the thing most likely to keep you unblocked.
const DefaultUserAgent = "fakestore/dev (+https://github.com/tamnd/fakestore-cli)"

// Host is the site this client talks to, and the host the URI driver in
// domain.go claims.
const Host = "fakestoreapi.com"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Rating holds the user-rating data embedded in each product.
type Rating struct {
	Rate  float64 `json:"rate"`
	Count int     `json:"count"`
}

// Product is a single item from the FakeStore catalogue.
type Product struct {
	ID          int     `kit:"id" json:"id"`
	Title       string  `json:"title"`
	Price       float64 `json:"price"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Image       string  `json:"image"`
	Rating      Rating  `json:"rating"`
}

// Category is a product category name, wrapped so kit can address it as a
// resource with an id field.
type Category struct {
	Name string `kit:"id" json:"name"`
}

// Client talks to fakestoreapi.com over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults: a 30s timeout, a 200ms
// minimum gap between requests, and five retries on transient errors.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		Rate:      200 * time.Millisecond,
		Retries:   5,
	}
}

// Get fetches url and returns the response body. It paces and retries
// according to the client's settings. The caller owns nothing extra; the body
// is read fully and closed here.
func (c *Client) Get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// ListProducts fetches products from the catalogue. Filtering by category,
// limiting the count, and sorting are all optional.
//
//   - If category is non-empty, GET /products/category/{category}
//   - Else if limit > 0, GET /products?limit={limit}
//   - Otherwise GET /products
//   - ?sort={sort} is appended when sort is non-empty.
func (c *Client) ListProducts(ctx context.Context, limit int, sort, category string) ([]Product, error) {
	var u string
	if category != "" {
		u = BaseURL + "/products/category/" + category
		if limit > 0 {
			u += "?limit=" + strconv.Itoa(limit)
			if sort != "" {
				u += "&sort=" + sort
			}
		} else if sort != "" {
			u += "?sort=" + sort
		}
	} else if limit > 0 {
		u = BaseURL + "/products?limit=" + strconv.Itoa(limit)
		if sort != "" {
			u += "&sort=" + sort
		}
	} else {
		u = BaseURL + "/products"
		if sort != "" {
			u += "?sort=" + sort
		}
	}

	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var products []Product
	if err := json.Unmarshal(body, &products); err != nil {
		return nil, fmt.Errorf("decode products: %w", err)
	}
	return products, nil
}

// GetProduct fetches a single product by its integer ID.
func (c *Client) GetProduct(ctx context.Context, id int) (*Product, error) {
	u := BaseURL + "/products/" + strconv.Itoa(id)
	body, err := c.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var p Product
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("decode product: %w", err)
	}
	return &p, nil
}

// ListCategories fetches all product category names and returns them as
// []Category so kit can address each one by its Name id.
func (c *Client) ListCategories(ctx context.Context) ([]Category, error) {
	body, err := c.Get(ctx, BaseURL+"/products/categories")
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal(body, &names); err != nil {
		return nil, fmt.Errorf("decode categories: %w", err)
	}
	out := make([]Category, len(names))
	for i, n := range names {
		out[i] = Category{Name: strings.TrimSpace(n)}
	}
	return out, nil
}
