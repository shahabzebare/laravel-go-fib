package fib_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	fib "github.com/shahabzebare/laravel-go-fib"
)

var ok = httpclienttest.JSON(map[string]string{"answer": "yes"})

func TestTheTokenIsRequestedAsAForm(t *testing.T) {
	t.Parallel()
	client, app, fake := newFIB(t, ok)

	if _, err := fib.Read(app.Context(), client); err != nil {
		t.Fatal(err)
	}

	tokens, calls := sent(fake)
	if len(tokens) != 1 || tokens[0].Method != http.MethodPost || tokens[0].URL != tokenURL {
		t.Fatalf("got token requests %v", tokens)
	}
	if got, want := string(tokens[0].Body), "client_id=test-client&client_secret="+clientSecret+"&grant_type=client_credentials"; got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
	if !slices.Equal(calls, []string{"Bearer token-1"}) {
		t.Errorf("sent the calls with %q", calls)
	}
}

func TestOneTokenServesManyCallsUntilTenSecondsBeforeItEnds(t *testing.T) {
	t.Parallel()
	client, app, fake := newFIB(t, ok)
	app.Freeze()
	read := func() {
		t.Helper()
		if _, err := fib.Read(app.Context(), client); err != nil {
			t.Fatal(err)
		}
	}

	read()
	read()
	app.Travel(49 * time.Second)
	read()
	assertSent(t, fake, 1, 3)

	app.Travel(time.Second)
	read()
	assertSent(t, fake, 2, 4)
}

func TestTwentyCallsAtOnceFetchOneToken(t *testing.T) {
	t.Parallel()
	client := fib.New()
	app := newApp(t, client, credentials)
	tokens := newTokens(60).(httpclienttest.AnswerFunc)
	fake := httpclienttest.New(app).
		Respond("*/token", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			// The other calls arrive while FIB takes its time.
			time.Sleep(50 * time.Millisecond)

			return tokens(req)
		})).
		Respond("*/things*", ok)

	for i, err := range atOnce(20, func() error { _, err := fib.Read(app.Context(), client); return err }) {
		if err != nil {
			t.Errorf("call %d: %v", i, err)
		}
	}
	assertSent(t, fake, 1, 20)
}

func TestCallsThatWaitShareAFailedTokenRequest(t *testing.T) {
	t.Parallel()
	client := fib.New()
	app := newApp(t, client, credentials)
	fake := httpclienttest.New(app).Respond("*/token", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		time.Sleep(300 * time.Millisecond)

		return httpclienttest.Status(401)
	}))

	for _, err := range atOnce(20, func() error { _, err := fib.Read(app.Context(), client); return err }) {
		if _, refused := errors.AsType[*fib.APIError](err); !refused {
			t.Errorf("got %v, want an APIError", err)
		}
	}
	assertSent(t, fake, 1, 0)
}

func TestACallerThatGivesUpDoesNotFailTheOthers(t *testing.T) {
	t.Parallel()
	client := fib.New()
	app := newApp(t, client, credentials)
	first, cancel := context.WithCancel(app.Context())
	asked := make(chan struct{})
	release := make(chan struct{})
	var count atomic.Int64
	tokens := newTokens(60).(httpclienttest.AnswerFunc)
	httpclienttest.New(app).
		Respond("*/token", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			if count.Add(1) == 1 {
				close(asked)
				<-release

				return httpclienttest.FailedConnection()
			}

			return tokens(req)
		})).
		Respond("*/things*", ok)

	failed, waited := make(chan error, 1), make(chan error, 1)
	go func() { _, err := fib.Read(first, client); failed <- err }()
	<-asked
	go func() { _, err := fib.Read(app.Context(), client); waited <- err }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	close(release)

	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("the canceled call got %v, want context.Canceled", err)
	}
	if err := <-waited; err != nil {
		t.Errorf("the waiting call got %v", err)
	}
}

func TestAWaitingCallStopsWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	client := fib.New()
	app := newApp(t, client, credentials)
	asked, release := make(chan struct{}), make(chan struct{})
	httpclienttest.New(app).
		Respond("*/token", httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
			close(asked)
			<-release

			return httpclienttest.Status(401)
		}))

	leader := make(chan struct{})
	go func() { defer close(leader); _, _ = fib.Read(app.Context(), client) }()
	<-asked
	ctx, cancel := context.WithTimeout(app.Context(), 20*time.Millisecond)
	defer cancel()
	_, err := fib.Read(ctx, client)
	close(release)
	<-leader

	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, fib.ErrResultUnknown) {
		t.Errorf("got %v, want a deadline error", err)
	}
}

func TestARefusedTokenIsReplacedOnce(t *testing.T) {
	t.Parallel()

	for name, send := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, httpclienttest.NewSequence(httpclienttest.Status(401), ok))

			if _, err := send(app.Context(), client); err != nil {
				t.Fatal(err)
			}
			if _, got := sent(fake); !slices.Equal(got, []string{"Bearer token-1", "Bearer token-2"}) {
				t.Errorf("sent the calls with %q", got)
			}
		})
		t.Run(name+" refused twice", func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, httpclienttest.Status(401))

			_, err := send(app.Context(), client)
			if refused, is := errors.AsType[*fib.APIError](err); !is || refused.Status != 401 || errors.Is(err, fib.ErrResultUnknown) {
				t.Errorf("got %v, want a 401 with a known result", err)
			}
			assertSent(t, fake, 2, 2)
		})
	}
}

func TestCallsRefusedAtOnceShareTheNewToken(t *testing.T) {
	t.Parallel()
	client, app, fake := newFIB(t, httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		if req.HasHeader("Authorization", "Bearer token-1") {
			time.Sleep(20 * time.Millisecond)

			return httpclienttest.Status(401)
		}

		return ok
	}))

	for _, err := range atOnce(20, func() error { _, err := fib.Write(app.Context(), client); return err }) {
		if err != nil {
			t.Error(err)
		}
	}
	if tokens, _ := sent(fake); len(tokens) != 2 {
		t.Errorf("sent %d token requests, want 2", len(tokens))
	}
}

func TestOnlyRepeatableCallsAreRepeated(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		answer        httpclienttest.Answer
		reads, writes int
		unknown       bool
	}{
		{"no answer", httpclienttest.FailedConnection(), 3, 1, true},
		{"500", httpclienttest.Status(500), 3, 1, true},
		{"503", httpclienttest.Status(503), 3, 1, true},
		{"429", httpclienttest.Status(429), 3, 1, false},
		{"404", httpclienttest.Status(404), 1, 1, false},
		{"406", httpclienttest.Status(406), 1, 1, false},
		{"a long wait", httpclienttest.Status(503).WithHeader("Retry-After", "60"), 1, 1, true},
	} {
		// The application's own client may repeat every request.
		for _, eager := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s eager=%t", test.name, eager), func(t *testing.T) {
				t.Parallel()
				http := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
					if eager {
						options.HTTP = func(client *httpclient.Client) *httpclient.Client {
							return client.Retry(5, time.Millisecond)
						}
					}
				})

				client, app, fake := newFIB(t, test.answer, http)
				_, err := fib.Read(app.Context(), client)
				if err == nil || errors.Is(err, fib.ErrResultUnknown) {
					t.Errorf("the read got %v, want an error with a known result", err)
				}
				assertSent(t, fake, 1, test.reads)

				client, app, fake = newFIB(t, test.answer, http)
				_, err = fib.Write(app.Context(), client)
				if err == nil || errors.Is(err, fib.ErrResultUnknown) != test.unknown || strings.Contains(err.Error(), "result is unknown") != test.unknown {
					t.Errorf("the write got %v, want unknown=%t", err, test.unknown)
				}
				assertSent(t, fake, 1, test.writes)
			})
		}
	}
}

func TestTheTokenRequestIsRepeated(t *testing.T) {
	t.Parallel()

	for name, send := range calls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := fib.New()
			app := newApp(t, client, credentials)
			fake := httpclienttest.New(app).
				Respond("*/token", httpclienttest.NewSequence(httpclienttest.FailedConnection(), httpclienttest.Status(503), newTokens(60))).
				Respond("*/things*", ok)

			if _, err := send(app.Context(), client); err != nil {
				t.Fatal(err)
			}
			assertSent(t, fake, 3, 1)
		})
	}
}

func TestAFailedTokenRequestLeavesTheResultKnown(t *testing.T) {
	t.Parallel()
	client := fib.New()
	app := newApp(t, client, credentials)
	fake := httpclienttest.New(app).Respond("*/token", httpclienttest.Status(500))

	_, err := fib.Write(app.Context(), client)
	if failed, is := errors.AsType[*fib.APIError](err); !is || failed.Operation != "token" || errors.Is(err, fib.ErrResultUnknown) {
		t.Errorf("got %v, want a token error with a known result", err)
	}
	assertSent(t, fake, 3, 0)
}

func TestATokenAnswerThatCannotBeReadIsAnError(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "<html>secret-body</html>", "{}", `{"access_token":""}`, `{"access_token":"secret-body\n","expires_in":60}`, `{"access_token":"secret-body","expires_in":"soon"}`} {
		client := fib.New()
		app := newApp(t, client, credentials)
		httpclienttest.New(app).Respond("*/token", httpclienttest.Text(body))

		_, err := fib.Read(app.Context(), client)
		if _, is := errors.AsType[*fib.InvalidAnswerError](err); !is || strings.Contains(everything(err), "secret-body") {
			t.Errorf("%q: got %v, want an InvalidAnswerError without the body", body, everything(err))
		}
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	var followed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/elsewhere", func(http.ResponseWriter, *http.Request) { followed.Store(true) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := fib.New()
	app := newApp(t, client, credentials, laraveltest.Env(map[string]string{"FIB_BASE_URL": server.URL + "/"}))
	_, err := fib.Read(app.Context(), client)

	if failed, is := errors.AsType[*fib.APIError](err); !is || failed.Status != http.StatusTemporaryRedirect || followed.Load() {
		t.Errorf("got %v, followed=%t, want a 307 that isn't followed", err, followed.Load())
	}
}

func TestTheFirstCallNamesTheMissingVariables(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		env  map[string]string
		want []string
	}{
		{nil, []string{"FIB_CLIENT_ID", "FIB_CLIENT_SECRET"}},
		{map[string]string{"FIB_CLIENT_ID": clientID}, []string{"FIB_CLIENT_SECRET"}},
		{map[string]string{"FIB_CLIENT_SECRET": clientSecret}, []string{"FIB_CLIENT_ID"}},
	} {
		client := fib.New()
		app := newApp(t, client, laraveltest.Env(test.env))
		fake := httpclienttest.New(app)

		_, err := fib.Read(app.Context(), client)
		missing, is := errors.AsType[*fib.MissingSettingsError](err)
		if !is || !slices.Equal(missing.Variables, test.want) || !strings.Contains(err.Error(), strings.Join(test.want, " and ")) {
			t.Errorf("got %v, want an error that names %v", err, test.want)
		}
		fake.AssertNothingSent()
	}
}

func TestErrorsKeepFIBsDetailsOutOfTheirText(t *testing.T) {
	t.Parallel()
	const name, iban = "Ahmed Hassan", "IQ23FIQB004073628710001"
	client, app, _ := newFIB(t, httpclienttest.JSON(map[string]any{
		"traceId": "trace-42",
		"errors": []map[string]string{
			{"code": "NOT_ACCEPTED", "title": name, "detail": "paid by " + iban},
			{"code": "for " + name},
		},
		"paidBy": map[string]string{"name": name, "iban": iban},
	}).WithStatus(406))

	_, err := fib.Write(app.Context(), client)
	failed, is := errors.AsType[*fib.APIError](err)
	if !is || failed.TraceID != "trace-42" || len(failed.Details) != 2 || failed.Details[0].Detail != "paid by "+iban {
		t.Fatalf("got %v with details, want FIB's own", err)
	}

	text := everything(err)
	for _, secret := range []string{name, iban, clientID, clientSecret, "token-1"} {
		if strings.Contains(text, secret) {
			t.Errorf("the error shows %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, "NOT_ACCEPTED") || !strings.Contains(text, "trace-42") || !strings.Contains(text, "406") {
		t.Errorf("the error leaves out the code, the trace ID or the status: %s", text)
	}
}

func TestABrokenAnswerIsNotQuoted(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)

			return
		}
		_, _ = conn.Write([]byte("Ahmed Hassan\r\n\r\n"))
		_ = conn.Close()
	}))
	t.Cleanup(server.Close)

	client := fib.New()
	app := newApp(t, client, credentials, laraveltest.Env(map[string]string{"FIB_BASE_URL": server.URL}))
	_, err := fib.Read(app.Context(), client)

	if _, is := errors.AsType[*fib.NoAnswerError](err); !is || strings.Contains(everything(err), "Ahmed") {
		t.Errorf("got %s, want a NoAnswerError without the answer", everything(err))
	}
}

func TestErrorsChooseTheirStatus(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		err  error
		want int
	}{
		{&fib.APIError{Status: 404}, 502},
		{&fib.InvalidAnswerError{}, 502},
		{&fib.NoAnswerError{}, 503},
		{&fib.MissingSettingsError{}, 500},
	} {
		if got := web.StatusOf(test.err); got != test.want {
			t.Errorf("%T: got %d, want %d", test.err, got, test.want)
		}
	}
}

// calls holds a call of each kind.
var calls = map[string]func(context.Context, *fib.Client) (*httpclient.Response, error){
	"read":  fib.Read,
	"write": fib.Write,
}

// atOnce runs fn in count goroutines and returns their errors.
func atOnce(count int, fn func() error) []error {
	errs := make([]error, count)
	var group sync.WaitGroup
	for i := range errs {
		group.Go(func() { errs[i] = fn() })
	}
	group.Wait()

	return errs
}

// everything returns all that fmt can print of err and the errors it wraps.
func everything(err error) string {
	var text strings.Builder
	for ; err != nil; err = errors.Unwrap(err) {
		fmt.Fprintf(&text, "%v\n%+v\n%#v\n%q\n", err, err, err, err)
	}

	return text.String()
}
