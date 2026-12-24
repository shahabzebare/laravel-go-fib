// Package fib connects Laravel Go applications to the First Iraqi Bank (FIB)
// API. It is an unofficial package, not made or endorsed by FIB.
package fib

import (
	"context"
	"fmt"
	"io"

	laravel "go.laravel.com"
)

// Client is the FIB package. Install it with laravel.Options.Packages.
type Client struct {
	configure  []func(cfg *Config)
	connection *connection
}

// New returns the package. Each configure function changes the settings that
// the package read from the environment.
func New(configure ...func(cfg *Config)) *Client {
	return &Client{configure: configure}
}

// Register installs the package in an application. It returns an error, which
// stops the application from starting, when a setting has a wrong value.
func (c *Client) Register(app *laravel.Registrar) error {
	cfg, err := readConfig(app, c.configure)
	if err != nil {
		return err
	}

	// Register can run more than once, so it builds everything anew.
	c.connection = newConnection(cfg)

	app.Services(c)
	app.Commands(&checkCommand{client: c})
	app.Bare(c.routes)

	return nil
}

// From returns the Client that ctx's application installed. It panics if the
// application doesn't list the package in its options.
func From(ctx context.Context) *Client {
	return laravel.ServicesOf[*Client](ctx)
}

// Format keeps the settings and the token that a Client holds out of
// everything fmt prints.
func (Client) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "fib.Client")
}
