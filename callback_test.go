package fib_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/eventtest"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	fib "github.com/shahabzebare/laravel-go-fib"
)

const callbackPath = "/fib/callback"

// callback is the body that FIB sends.
func callback(status string) map[string]any {
	return map[string]any{"id": paymentID, "status": status}
}

func statusAnswer(status string) httpclienttest.Answer {
	return httpclienttest.JSON(map[string]any{
		"status": status,
		"amount": map[string]any{"amount": 5000, "currency": "IQD"},
	})
}

// listen adds a listener to the application.
func listen(handle func(ctx context.Context, e fib.PaymentUpdated) error) laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Listeners = append(options.Listeners, laravel.Listen(handle))
	})
}

func TestACallbackSendsFIBsStatusAndNotItsOwn(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ claimed, confirmed string }{
		{"PAID", "UNPAID"},
		{"UNPAID", "PAID"},
		{"PAID", "PAID"},
		{"PAID", "SOMETHING_NEW"},
	} {
		_, app, fake := newFIB(t, statusAnswer(test.confirmed))
		events := eventtest.New(app)

		if res := app.PostJSON(callbackPath, callback(test.claimed)).AssertAccepted(); res.Body != "" {
			t.Errorf("answered with the body %q, want none", res.Body)
		}

		want := fib.PaymentUpdated{Payment: fib.Payment{ID: paymentID, Status: fib.Status(test.confirmed), Amount: 5000}}
		if got := events.Dispatched[fib.PaymentUpdated](); len(got) != 1 || got[0] != want {
			t.Errorf("claimed %s: dispatched %+v, want %+v", test.claimed, got, want)
		}
		if req := onlyCall(t, fake); req.Method != http.MethodGet || req.URL != paymentsURL+"/"+paymentID+"/status" {
			t.Errorf("sent %s %s", req.Method, req.URL)
		}
	}
}

func TestACallbackNeedsOnlyAnID(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"id":"` + paymentID + `"}`,
		`{"id":"` + paymentID + `","status":{"odd":[1]},"somethingNew":true}`,
	} {
		for _, contentType := range []string{"application/json", "text/plain", ""} {
			_, app, _ := newFIB(t, ok)
			events := eventtest.New(app)

			app.PostBody(callbackPath, contentType, []byte(body)).AssertAccepted()
			events.AssertDispatchedTimes[fib.PaymentUpdated](1)
		}
	}
}

func TestACallbackWithoutAUsableIDNeverReachesFIB(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		"", "<html>", "id=" + paymentID, "null", "[]", "{}", `"` + paymentID + `"`,
		`{"id":""}`, `{"id":null}`, `{"id":7}`, `{"ID":"` + paymentID + `"}`,
		`{"id":"../x"}`, `{"id":"a/b"}`, `{"id":"a?b"}`, `{"id":"%2e%2e"}`, `{"id":"ڕ"}`,
		`{"id":"` + strings.Repeat("a", 129) + `"}`,
		`{"id":"` + paymentID + `"`,
	} {
		_, app, fake := newFIB(t, ok)
		events := eventtest.New(app)

		if res := app.PostBody(callbackPath, "application/json", []byte(body)); res.Status != http.StatusBadRequest {
			t.Errorf("%.60q: answered %d, want 400", body, res.Status)
		}
		fake.AssertNothingSent()
		events.AssertNothingDispatched()
		app.AssertNothingReported()
	}
}

func TestACallbackForAPaymentThatFIBDoesNotKnow(t *testing.T) {
	t.Parallel()
	_, app, fake := newFIB(t, httpclienttest.Status(404))
	events := eventtest.New(app)

	app.PostJSON(callbackPath, callback("PAID")).AssertNotFound().AssertNothingReported()
	assertSent(t, fake, 1, 1)
	events.AssertNothingDispatched()
}

func TestACallbackThatCannotBeCheckedIsUnavailable(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		token, answer httpclienttest.Answer
		calls         int
	}{
		"FIB is down":           {newTokens(60), httpclienttest.Status(503), 3},
		"FIB doesn't answer":    {newTokens(60), httpclienttest.FailedConnection(), 3},
		"FIB refuses the call":  {newTokens(60), httpclienttest.Status(403), 1},
		"FIB refuses the token": {newTokens(60), httpclienttest.Status(401), 2},
		"an unreadable answer":  {newTokens(60), httpclienttest.Text("<html>"), 1},
		// This 404 comes from a wrong server address, not from the payment.
		"no token server": {httpclienttest.Status(404), ok, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := newApp(t, fib.New(), credentials)
			fake := httpclienttest.New(app).
				Respond("*/openid-connect/token", test.token).
				Respond("*/protected/v1/payments*", test.answer)
			events := eventtest.New(app)

			res := app.PostJSON(callbackPath, callback("PAID")).AssertServiceUnavailable()
			if len(res.Reported) != 1 {
				t.Errorf("reported %v, want one error", res.Reported)
			}
			if _, calls := sent(fake); len(calls) != test.calls {
				t.Errorf("sent %d calls, want %d", len(calls), test.calls)
			}
			events.AssertNothingDispatched()
		})
	}
}

func TestACallbackWithoutCredentialsNamesThemInTheLog(t *testing.T) {
	t.Parallel()
	app := newApp(t, fib.New())
	fake := httpclienttest.New(app)

	app.PostJSON(callbackPath, callback("PAID")).
		AssertServiceUnavailable().
		AssertReportedWhere(func(err *fib.MissingSettingsError) bool { return len(err.Variables) == 2 })
	fake.AssertNothingSent()
}

func TestAFailingListenerAlwaysAnswers500(t *testing.T) {
	t.Parallel()

	for _, failure := range []error{
		errors.New("the database is down"),
		// These carry a status that would mean something else to FIB.
		web.Errorf(http.StatusNotFound, "no such order"),
		&fib.NoAnswerError{Operation: "refund payment", Reason: "it timed out"},
	} {
		_, app, _ := newFIB(t, statusAnswer("PAID"), listen(func(context.Context, fib.PaymentUpdated) error {
			return failure
		}))

		app.PostJSON(callbackPath, callback("PAID")).AssertInternalServerError().AssertReported(failure)
	}
}

func TestSyncSendsTheSameEventAsACallback(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"UNPAID", "PAID", "SOMETHING_NEW"} {
		client, app, _ := newFIB(t, statusAnswer(status))
		events := eventtest.New(app)

		payment, err := client.SyncPayment(app.Context(), paymentID)
		if err != nil {
			t.Fatal(err)
		}
		app.PostJSON(callbackPath, callback("DECLINED")).AssertAccepted()

		got := events.Dispatched[fib.PaymentUpdated]()
		if len(got) != 2 || got[0] != got[1] || got[0].Payment != *payment || payment.Status != fib.Status(status) {
			t.Errorf("%s: sync returned %+v, and the events were %+v", status, payment, got)
		}
	}
}

func TestSyncReturnsWhatWentWrong(t *testing.T) {
	t.Parallel()

	client, app, fake := newFIB(t, ok)
	events := eventtest.New(app)
	if _, err := client.SyncPayment(app.Context(), "../x"); !isError[*fib.InvalidInputError](err) {
		t.Errorf("got %v, want an InvalidInputError", err)
	}
	fake.AssertNothingSent()
	events.AssertNothingDispatched()

	client, app, _ = newFIB(t, httpclienttest.Status(404))
	events = eventtest.New(app)
	if _, err := client.SyncPayment(app.Context(), paymentID); !isError[*fib.APIError](err) {
		t.Errorf("got %v, want an APIError", err)
	}
	events.AssertNothingDispatched()

	failure := errors.New("the database is down")
	client, app, _ = newFIB(t, ok, listen(func(context.Context, fib.PaymentUpdated) error { return failure }))
	if _, err := client.SyncPayment(app.Context(), paymentID); !errors.Is(err, failure) {
		t.Errorf("got %v, want the listener's error", err)
	}
}

func isError[E error](err error) bool {
	_, is := errors.AsType[E](err)

	return is
}

func TestTheCallbackPathCanBeChanged(t *testing.T) {
	t.Parallel()
	_, app, _ := newFIB(t, ok, laraveltest.Env(map[string]string{"FIB_CALLBACK_PATH": "/hooks/fib"}))

	if got := app.Route("fib.callback"); !strings.HasSuffix(got, "/hooks/fib") {
		t.Errorf("the route fib.callback is at %s", got)
	}
	app.PostJSON("/hooks/fib", callback("PAID")).AssertAccepted()
	app.PostJSON(callbackPath, callback("PAID")).AssertNotFound()
}

func TestTheCallbackLogsNoSecretsOrCustomerData(t *testing.T) {
	t.Parallel()

	paid := `{"status":"PAID","amount":{"amount":5000,"currency":"IQD"},"paidBy":{"name":"Ahmed Hassan","iban":"IQ23FIQB004073628710001"}}`
	for name, answer := range map[string]httpclienttest.Answer{
		"paid":       httpclienttest.Text(paid),
		"failed":     httpclienttest.Text(paid).WithStatus(500),
		"unreadable": httpclienttest.Text(paid + "}"),
	} {
		var logged bytes.Buffer
		handler := slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})
		_, app, _ := newFIB(t, answer,
			listen(func(ctx context.Context, e fib.PaymentUpdated) error {
				slog.New(handler).InfoContext(ctx, "Payment updated.", "event", e)

				return fmt.Errorf("handling %+v", e)
			}),
			laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
				options.LogHandler = func(slog.Handler, *config.Env) (slog.Handler, error) {
					return handler, nil
				}
			}))

		res := app.PostJSON(callbackPath, callback("PAID")).AssertServerError()
		if logged.Len() == 0 {
			t.Errorf("%s: nothing was logged", name)
		}
		for _, private := range []string{"Ahmed", "IQ23", clientSecret, clientID, "token-1"} {
			if strings.Contains(logged.String()+res.Body, private) {
				t.Errorf("%s: shows %q:\n%s\n%s", name, private, &logged, res.Body)
			}
		}
	}
}
