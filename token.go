package fib

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

const (
	tokenPath = "/auth/realms/fib-online-shop/protocol/openid-connect/token"
	// renewBefore is how long before its end a token is replaced.
	renewBefore = 10 * time.Second
	// maxLifetime keeps an absurd lifetime from overflowing.
	maxLifetime = 24 * time.Hour
)

// token is an access token and when to replace it.
type token struct {
	value   string
	renewAt time.Time
}

// tokens keeps FIB's token in memory and shares it between calls. When many
// calls need a new token at once, one of them asks FIB and the others wait.
type tokens struct {
	fetch func(ctx context.Context) (token, error)

	mu      sync.Mutex
	current token
	request *tokenRequest
}

// tokenRequest is a request for a token that's under way. Its other fields may
// be read once done is closed.
type tokenRequest struct {
	done  chan struct{}
	token token
	err   error
	// abandoned says that the caller that asked FIB gave up, so its error
	// says nothing about the callers that wait.
	abandoned bool
}

// get returns a token that's still good. refused is the token that FIB just
// answered 401 to, or empty.
func (t *tokens) get(ctx context.Context, refused string) (string, error) {
	for {
		t.mu.Lock()
		if t.current.value != "" && t.current.value != refused && date.Now(ctx).Before(t.current.renewAt) {
			defer t.mu.Unlock()

			return t.current.value, nil
		}
		request := t.request
		if request == nil {
			request = &tokenRequest{done: make(chan struct{}), abandoned: true}
			t.request = request
			t.mu.Unlock()
			t.run(ctx, request)

			return request.token.value, request.err
		}
		t.mu.Unlock()

		select {
		case <-ctx.Done():
			return "", noAnswer(&httpclient.ConnectionError{Err: ctx.Err()}, tokenCall)
		case <-request.done:
		}
		if !request.abandoned {
			return request.token.value, request.err
		}
	}
}

// run asks FIB for a token and shares the outcome. It cleans up when fetch
// panics too, so waiting callers never hang.
func (t *tokens) run(ctx context.Context, request *tokenRequest) {
	defer func() {
		t.mu.Lock()
		if request.token.value != "" {
			t.current = request.token
		}
		t.request = nil
		t.mu.Unlock()
		close(request.done)
	}()

	request.token, request.err = t.fetch(ctx)
	request.abandoned = request.err != nil && ctx.Err() != nil
}

var tokenCall = call{operation: "token", method: http.MethodPost, path: tokenPath, repeatable: true}

// fetchToken asks FIB for a new token.
func (c *connection) fetchToken(ctx context.Context) (token, error) {
	if err := c.cfg.missing(); err != nil {
		return token{}, err
	}

	// The lifetime counts from before the request, so a slow answer can't make
	// a token look younger than it is.
	asked := date.Now(ctx)
	res, _, err := transmit(ctx, c.client.Form(url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
	}), tokenCall, maxTries)
	if err != nil {
		return token{}, err
	}

	answer, err := res.JSON[struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}]()
	if err != nil || !isToken(answer.AccessToken) {
		return token{}, &InvalidAnswerError{Operation: tokenCall.operation, Status: res.Status}
	}
	lifetime := time.Duration(min(max(answer.ExpiresIn, 0), int64(maxLifetime/time.Second))) * time.Second

	return token{value: answer.AccessToken, renewAt: asked.Add(lifetime - renewBefore)}, nil
}

// isToken reports whether value can be sent in a header.
func isToken(value string) bool {
	for i := range len(value) {
		if value[i] <= ' ' || value[i] >= 0x7f {
			return false
		}
	}

	return value != ""
}
