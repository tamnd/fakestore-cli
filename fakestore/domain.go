package fakestore

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes fakestore as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/fakestore-cli/fakestore"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then
// dereferences fakestore:// URIs by routing to the operations Register
// installs. The same Domain also builds the standalone fakestore binary
// (see cli.NewApp), so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the fakestore driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "fakestore",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "fakestore",
			Short:  "A command line for the FakeStore API.",
			Long: `A command line for the FakeStore API (fakestoreapi.com).

fakestore reads public FakeStore data over plain HTTPS, shapes it into
clean records, and prints output that pipes into the rest of your tools. No API
key, nothing to run alongside it.`,
			Site: Host,
			Repo: "https://github.com/tamnd/fakestore-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// products: list products with optional limit, sort, and category filters.
	kit.Handle(app, kit.OpMeta{
		Name: "products", Group: "read", List: true,
		Summary: "List products", URIType: "product",
	}, listProducts)

	// product: fetch a single product by numeric ID.
	kit.Handle(app, kit.OpMeta{
		Name: "product", Group: "read", Single: true,
		Summary: "Get a product by ID", URIType: "product", Resolver: true,
		Args: []kit.Arg{{Name: "id", Help: "product ID"}},
	}, getProduct)

	// categories: list all product categories.
	kit.Handle(app, kit.OpMeta{
		Name: "categories", Group: "read", List: true,
		Summary: "List all product categories", URIType: "category",
	}, listCategories)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type productsInput struct {
	Limit    int     `kit:"flag,inherit" help:"max products" default:"20"`
	Sort     string  `kit:"flag" help:"sort direction: asc|desc"`
	Category string  `kit:"flag" help:"category filter"`
	Client   *Client `kit:"inject"`
}

type productInput struct {
	ID     int     `kit:"arg" help:"product ID"`
	Client *Client `kit:"inject"`
}

type categoriesInput struct {
	Client *Client `kit:"inject"`
}

// --- handlers ---

func listProducts(ctx context.Context, in productsInput, emit func(*Product) error) error {
	products, err := in.Client.ListProducts(ctx, in.Limit, in.Sort, in.Category)
	if err != nil {
		return mapErr(err)
	}
	for i := range products {
		if err := emit(&products[i]); err != nil {
			return err
		}
	}
	return nil
}

func getProduct(ctx context.Context, in productInput, emit func(*Product) error) error {
	p, err := in.Client.GetProduct(ctx, in.ID)
	if err != nil {
		return mapErr(err)
	}
	return emit(p)
}

func listCategories(ctx context.Context, in categoriesInput, emit func(*Category) error) error {
	cats, err := in.Client.ListCategories(ctx)
	if err != nil {
		return mapErr(err)
	}
	for i := range cats {
		if err := emit(&cats[i]); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver: the URI-native string functions, pure and network-free ---

// Classify turns any accepted input — a bare product ID, a category name, or a
// full fakestoreapi.com URL — into the canonical (type, id).
//
//   - All digits → ("product", id)
//   - Looks like a category name (letters/spaces/apostrophes) → ("category", input)
//   - Otherwise → ("query", input)
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty fakestore reference")
	}

	// Strip a full URL.
	for _, prefix := range []string{
		"https://" + Host + "/products/category/",
		"http://" + Host + "/products/category/",
	} {
		if strings.HasPrefix(input, prefix) {
			return "category", strings.TrimPrefix(input, prefix), nil
		}
	}
	for _, prefix := range []string{
		"https://" + Host + "/products/",
		"http://" + Host + "/products/",
	} {
		if strings.HasPrefix(input, prefix) {
			rest := strings.TrimPrefix(input, prefix)
			// if rest is numeric it's a product id
			if isNumeric(rest) {
				return "product", rest, nil
			}
			return "category", rest, nil
		}
	}

	// Bare numeric → product id
	if isNumeric(input) {
		return "product", input, nil
	}

	// Looks like a category name (only letters, spaces, apostrophes/hyphens)
	if isCategoryLike(input) {
		return "category", input, nil
	}

	return "query", input, nil
}

// Locate returns the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "product":
		return fmt.Sprintf("%s/products/%s", BaseURL, id), nil
	case "category":
		return fmt.Sprintf("%s/products/category/%s", BaseURL, id), nil
	default:
		return "", errs.Usage("fakestore has no resource type %q", uriType)
	}
}

// --- helpers ---

// isNumeric returns true if s is a non-empty string of ASCII digits.
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// isCategoryLike returns true for strings that look like a category name:
// only letters, digits, spaces, apostrophes, and hyphens.
func isCategoryLike(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '\'' && r != '-' {
			return false
		}
	}
	return true
}

// mapErr converts a library error into the kit error kind that carries the
// right exit code.
func mapErr(err error) error {
	return err
}
