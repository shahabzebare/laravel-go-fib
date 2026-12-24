package fib_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	fib "github.com/shahabzebare/laravel-go-fib"
)

const (
	clientID     = "test-client"
	clientSecret = "test-secret-5e1f"
	tokenURL     = "https://fib-stage.fib.iq/auth/realms/fib-online-shop/protocol/openid-connect/token"
)

func newApp(t testing.TB, client *fib.Client, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{client},
	}, with...)
}

// credentials gives the application made-up credentials.
var credentials = laraveltest.Env(map[string]string{
	"FIB_CLIENT_ID":     clientID,
	"FIB_CLIENT_SECRET": clientSecret,
})

// newFIB returns an application with credentials, and a fake FIB that hands
// out the tokens token-1, token-2 and so on, and gives answer to other calls.
func newFIB(t testing.TB, answer httpclienttest.Answer, with ...laraveltest.Option) (*fib.Client, *laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()

	client := fib.New()
	app := newApp(t, client, append([]laraveltest.Option{credentials}, with...)...)
	fake := httpclienttest.New(app).
		Respond("*/openid-connect/token", newTokens(60)).
		Respond("*/things*", answer).
		PreventStrayRequests()

	return client, app, fake
}

func newTokens(expiresIn int) httpclienttest.Answer {
	var count atomic.Int64

	return httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		return httpclienttest.JSON(map[string]any{
			"access_token": fmt.Sprintf("token-%d", count.Add(1)),
			"expires_in":   expiresIn,
			"token_type":   "Bearer",
		})
	})
}

// sent returns the requests for tokens, and the Authorization header of every
// other request.
func sent(fake *httpclienttest.Fake) (tokens []*httpclienttest.Request, calls []string) {
	for _, req := range fake.Sent() {
		if strings.HasSuffix(req.URL, "/token") {
			tokens = append(tokens, req)
		} else {
			calls = append(calls, req.Header.Get("Authorization"))
		}
	}

	return tokens, calls
}

func assertSent(t testing.TB, fake *httpclienttest.Fake, wantTokens, wantCalls int) {
	t.Helper()

	tokens, calls := sent(fake)
	if len(tokens) != wantTokens || len(calls) != wantCalls {
		t.Errorf("sent %d token requests and %d calls, want %d and %d", len(tokens), len(calls), wantTokens, wantCalls)
	}
}
