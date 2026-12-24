package fib

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/console"
)

// checkCommand is the fib:check command.
type checkCommand struct {
	client *Client
}

func (*checkCommand) Name() string { return "fib:check" }

func (*checkCommand) Description() string {
	return "Show which FIB server is used and check the credentials"
}

func (c *checkCommand) Run(ctx context.Context, out *console.Console) error {
	connection := c.client.connection

	out.Linef("Environment: %s", string(connection.cfg.Environment))
	if connection.cfg.BaseURL == "" {
		out.Linef("Server: %s", connection.cfg.server())
	} else {
		out.Linef("Server: %s (replaces the environment's own server)", connection.cfg.server())
	}

	// This asks FIB each time, because a token in memory says nothing about
	// the credentials now.
	_, err := connection.fetchToken(ctx)
	if err == nil {
		out.Success("FIB accepted the credentials.")

		return nil
	}
	if ctx.Err() != nil {
		return err
	}

	// Failing a check isn't a bug in the application, so the command prints
	// the problem instead of reporting it.
	out.Error(err.Error())
	if refused, ok := errors.AsType[*APIError](err); ok && refusesCredentials(refused.Status) {
		out.Error("FIB refused the credentials. Check FIB_CLIENT_ID and FIB_CLIENT_SECRET, and that they belong to this server.")
	}

	return console.Exit(1)
}

func refusesCredentials(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden
}
