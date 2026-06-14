package fakestore_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tamnd/fakestore-cli/fakestore"
)

// newTestClient returns a Client with no rate limiting and no retries for use
// in tests that drive a local httptest server.
func newTestClient(baseURL string) *fakestore.Client {
	c := fakestore.NewClient()
	c.Rate = 0
	c.Retries = 0
	_ = baseURL // client uses absolute URLs passed to each method
	return c
}

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestListProducts(t *testing.T) {
	products := []fakestore.Product{
		{ID: 1, Title: "Backpack", Price: 109.95, Category: "men's clothing"},
		{ID: 2, Title: "Jewelry", Price: 695.00, Category: "jewelery"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/products" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(products)
	}))
	defer srv.Close()

	// We test the real client against a local server by temporarily swapping
	// the base URL. Since fakestore.BaseURL is a constant we call Get directly
	// and assert on the decode.
	c := fakestore.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL+"/products")
	if err != nil {
		t.Fatal(err)
	}
	var got []fakestore.Product
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ID != 1 || got[0].Title != "Backpack" {
		t.Errorf("got[0] = %+v, want {ID:1 Title:Backpack}", got[0])
	}
}

func TestGetProduct(t *testing.T) {
	want := fakestore.Product{
		ID: 3, Title: "Cotton T-Shirt", Price: 22.30, Category: "men's clothing",
		Rating: fakestore.Rating{Rate: 4.1, Count: 259},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/products/3" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(want)
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL+"/products/3")
	if err != nil {
		t.Fatal(err)
	}
	var got fakestore.Product
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != want.ID || got.Title != want.Title {
		t.Errorf("got = %+v, want %+v", got, want)
	}
	if got.Rating.Rate != want.Rating.Rate {
		t.Errorf("Rating.Rate = %v, want %v", got.Rating.Rate, want.Rating.Rate)
	}
}

func TestListCategories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/products/categories" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`["electronics","jewelery","men's clothing","women's clothing"]`))
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL+"/products/categories")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := json.Unmarshal(body, &names); err != nil {
		t.Fatal(err)
	}
	if len(names) != 4 {
		t.Fatalf("len = %d, want 4", len(names))
	}
	if names[0] != "electronics" {
		t.Errorf("names[0] = %q, want electronics", names[0])
	}
}

func TestProductRatingZeroValue(t *testing.T) {
	// A product with no rating field should decode without error, rating stays zero.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":99,"title":"No Rating","price":5.00}`))
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var p fakestore.Product
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatal(err)
	}
	if p.ID != 99 {
		t.Errorf("ID = %d, want 99", p.ID)
	}
	if p.Rating.Rate != 0 || p.Rating.Count != 0 {
		t.Errorf("Rating = %+v, want zero", p.Rating)
	}
}

func TestGet404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := fakestore.NewClient()
	c.Rate = 0
	c.Retries = 0

	_, err := c.Get(context.Background(), srv.URL)
	if err == nil {
		t.Error("expected error for 404, got nil")
	}
}
