// Package fib connects Laravel Go applications to the First Iraqi Bank (FIB)
// API. It is an unofficial package, not made or endorsed by FIB.
package fib

import (
	"context"

	laravel "go.laravel.com"
)

// Client is the FIB package. Install it with laravel.Options.Packages.
type Client struct{}

// New returns the package.
func New() *Client {
	return &Client{}
}

// Register installs the package in an application.
func (c *Client) Register(app *laravel.Registrar) error {
	app.Services(c)

	return nil
}

// From returns the Client that ctx's application installed. It panics if the
// application doesn't list the package in its options.
func From(ctx context.Context) *Client {
	return laravel.ServicesOf[*Client](ctx)
}
