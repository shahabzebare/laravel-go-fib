package fib

// Settings returns the settings that c runs with, for the tests.
func Settings(c *Client) Config { return c.connection.cfg }
