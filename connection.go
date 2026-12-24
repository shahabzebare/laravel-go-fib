package fib

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/httpclient"
)

const (
	// maxTries is how often a call that's safe to repeat is sent.
	maxTries = 3
	// tryTimeout is how long one of those tries waits for its answer.
	tryTimeout = 10 * time.Second
	// callTimeout is how long a call may take, with all its tries.
	callTimeout = 30 * time.Second
)

// call is one call to FIB.
type call struct {
	// operation names the call in errors.
	operation string
	method    string
	// path may hold {name} placeholders, which parameters fill in.
	path       string
	parameters []any
	// body is sent as JSON, unless it's nil.
	body any
	// repeatable says that the call changes nothing at FIB, so it may be sent
	// again when it fails. Never set it on a create, cancel, refund or
	// authorize call.
	repeatable bool
}

// connection sends calls to FIB with one application's settings.
type connection struct {
	cfg    Config
	client *httpclient.Client
	tokens *tokens
}

func newConnection(cfg Config) *connection {
	c := &connection{
		cfg: cfg,
		// Starting from BaseURL sends each request through the client of the
		// application in the context, so tests can fake FIB.
		client: httpclient.BaseURL(cfg.server()).
			AcceptJSON().
			// Following a redirect could repeat a call, or send the
			// credentials to another server.
			CheckRedirect(func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			}),
	}
	c.tokens = &tokens{fetch: c.fetchToken}

	return c
}

// send sends a call with a token and returns FIB's 2xx answer. When FIB refuses
// the token, it gets a new one and sends the call once more. That's safe for
// every call, because FIB didn't act on the first one.
func (c *connection) send(ctx context.Context, call call) (*httpclient.Response, error) {
	if call.repeatable {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, callTimeout)
		defer cancel()
	}

	client := c.client.URLParameters(call.parameters...)
	if call.body != nil {
		client = client.JSON(call.body)
	}

	token, err := c.tokens.get(ctx, "")
	if err != nil {
		return nil, err
	}
	res, tries, err := transmit(ctx, client.Token(token), call, maxTries)
	if refused, ok := errors.AsType[*APIError](err); !ok || refused.Status != http.StatusUnauthorized {
		return res, err
	}

	token, err = c.tokens.get(ctx, token)
	if err != nil {
		return nil, err
	}
	res, _, err = transmit(ctx, client.Token(token), call, max(maxTries-tries, 1))

	return res, err
}

// sendLogin sends a call of Login with FIB and returns FIB's 2xx answer. These
// calls carry their own credentials instead of a token.
func (c *connection) sendLogin(ctx context.Context, call call) (*httpclient.Response, error) {
	if err := c.cfg.missingSSO(); err != nil {
		return nil, err
	}

	// The address can hold a login code, so RedactURL keeps it out of debug
	// logs and traces.
	client := c.client.URLParameters(call.parameters...).
		BasicAuth(c.cfg.SSOClientID, c.cfg.SSOClientSecret).
		RedactURL()
	res, _, err := transmit(ctx, client, call, maxTries)

	return res, err
}

// transmit sends a call through client, up to limit times if it's repeatable
// and once if it isn't. It also returns how often it sent the call.
func transmit(ctx context.Context, client *httpclient.Client, call call, limit int) (*httpclient.Response, int, error) {
	// The application's own HTTP client may repeat requests or limit their
	// time, so each call sets all of these itself.
	if call.repeatable {
		client = client.Timeout(tryTimeout).
			Retry(limit, 250*time.Millisecond, time.Second).
			RetryWhen(func(err error, _ int) bool { return isTemporary(err) })
	} else {
		client = client.Timeout(callTimeout).Retry(1)
	}

	tries := 0
	res, err := client.TotalTimeout(callTimeout).
		BeforeSending(func(*http.Request) error {
			tries++

			return nil
		}).
		Send(ctx, call.method, call.path)
	if err != nil {
		return nil, tries, translate(err, call)
	}

	return res, tries, nil
}

// isTemporary reports whether a repeatable call may succeed when it's sent
// again: no answer came, or FIB answered 429 or 5xx.
func isTemporary(err error) bool {
	if failed, ok := errors.AsType[*httpclient.StatusError](err); ok {
		return failed.Response.Status == http.StatusTooManyRequests || failed.Response.ServerError()
	}
	_, unanswered := errors.AsType[*httpclient.ConnectionError](err)

	return unanswered
}
