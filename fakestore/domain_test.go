package fakestore

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string
// functions and the host wiring (mint, body, resolve), which need no network.
// HTTP behaviour is covered in fakestore_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "fakestore" {
		t.Errorf("Scheme = %q, want fakestore", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "fakestore" {
		t.Errorf("Identity.Binary = %q, want fakestore", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		// bare product ID
		{"1", "product", "1"},
		{"42", "product", "42"},
		// category names
		{"electronics", "category", "electronics"},
		{"men's clothing", "category", "men's clothing"},
		{"women's clothing", "category", "women's clothing"},
		{"jewelery", "category", "jewelery"},
		// full product URL
		{"https://" + Host + "/products/7", "product", "7"},
		// full category URL
		{"https://" + Host + "/products/category/electronics", "category", "electronics"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	cases := []struct {
		typ  string
		id   string
		want string
	}{
		{"product", "1", "https://" + Host + "/products/1"},
		{"category", "electronics", "https://" + Host + "/products/category/electronics"},
	}
	for _, tc := range cases {
		got, err := Domain{}.Locate(tc.typ, tc.id)
		if err != nil || got != tc.want {
			t.Errorf("Locate(%q, %q) = (%q, %v), want (%q, nil)",
				tc.typ, tc.id, got, err, tc.want)
		}
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "foo")
	if err == nil {
		t.Error("Locate with unknown type should return an error")
	}
}

// TestHostWiring mounts the driver in a kit Host and checks the round trip.
func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	p := &Product{
		ID:       1,
		Title:    "Test Product",
		Price:    9.99,
		Category: "electronics",
	}
	u, err := h.Mint(p)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if want := "fakestore://product/1"; u.String() != want {
		t.Errorf("Mint = %q, want %q", u.String(), want)
	}

	got, err := h.ResolveOn("fakestore", "5")
	if err != nil || got.String() != "fakestore://product/5" {
		t.Errorf("ResolveOn = (%q, %v), want fakestore://product/5", got.String(), err)
	}
}
