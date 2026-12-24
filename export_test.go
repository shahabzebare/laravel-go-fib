package fib

import (
	"context"

	"go.laravel.com/httpclient"
)

// These give the tests what no exported method uses yet.

// Settings returns the settings that c runs with.
func Settings(c *Client) Config { return c.connection.cfg }

// Read sends a call that's safe to repeat.
func Read(ctx context.Context, c *Client) (*httpclient.Response, error) {
	return c.connection.send(ctx, call{operation: "read", method: "GET", path: "/things/{id}", parameters: []any{"id", "7"}, repeatable: true})
}

// Write sends a call that must not be repeated.
func Write(ctx context.Context, c *Client) (*httpclient.Response, error) {
	return c.connection.send(ctx, call{operation: "write", method: "POST", path: "/things", body: map[string]int{"amount": 5000}})
}
