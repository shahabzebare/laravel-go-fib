package fib_test

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync/atomic"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"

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

const (
	paymentID = "4d6f7625-60f7-48e3-82e3-b4592a4eb993"
	payoutID  = "0b1c7a52-3f0e-4c58-9a55-6d1f2e8b7c10"
	// testIBAN is made up, and its check digits are right.
	testIBAN = "IQ23FIQB004073628710001"
)

// ok answers every payment and payout call with success.
var ok = httpclienttest.JSON(map[string]any{
	"paymentId": paymentID,
	"payoutId":  payoutID,
	"status":    "UNPAID",
	"amount":    map[string]any{"amount": 5000, "currency": "IQD"},
})

// check sends the call that's safe to repeat.
func check(ctx context.Context, client *fib.Client) error {
	_, err := client.CheckPayment(ctx, paymentID)

	return err
}

// create sends a call that must not be repeated.
func create(ctx context.Context, client *fib.Client) error {
	_, err := client.CreatePayment(ctx, fib.NewPayment{Amount: 5000})

	return err
}

// writes holds every call that must not be repeated.
var writes = map[string]func(context.Context, *fib.Client) error{
	"create": create,
	"cancel": func(ctx context.Context, client *fib.Client) error { return client.CancelPayment(ctx, paymentID) },
	"refund": func(ctx context.Context, client *fib.Client) error { return client.RefundPayment(ctx, paymentID) },
	"create payout": func(ctx context.Context, client *fib.Client) error {
		_, err := client.CreatePayout(ctx, fib.NewPayout{Amount: numeric.FromInt(5000), Currency: fib.CurrencyIQD, IBAN: testIBAN})

		return err
	},
	"authorize payout": func(ctx context.Context, client *fib.Client) error { return client.AuthorizePayout(ctx, payoutID) },
}

// calls holds every payment and payout call.
var calls = func() map[string]func(context.Context, *fib.Client) error {
	all := maps.Clone(writes)
	all["check"] = check
	all["check payout"] = func(ctx context.Context, client *fib.Client) error {
		_, err := client.CheckPayout(ctx, payoutID)

		return err
	}

	return all
}()

// newFIB returns an application with credentials, and a fake FIB that hands
// out the tokens token-1, token-2 and so on, and gives answer to other calls.
func newFIB(t testing.TB, answer httpclienttest.Answer, with ...laraveltest.Option) (*fib.Client, *laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()

	client := fib.New()
	app := newApp(t, client, append([]laraveltest.Option{credentials}, with...)...)
	fake := httpclienttest.New(app).
		Respond("*/openid-connect/token", newTokens(60)).
		Respond("*/protected/v1/pay*", answer).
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
