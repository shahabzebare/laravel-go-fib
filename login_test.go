package fib_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	fib "github.com/shahabzebare/laravel-go-fib"
)

const (
	ssoClientID     = "test-sso-client"
	ssoClientSecret = "test-sso-secret-9b2d"
	loginCode       = "E123ABC123AB"
	loginURL        = "https://fib-stage.fib.iq/external/v1/sso"
	loginKey        = "fib_login"
)

// personal holds everything in personAnswer that must stay private.
var personal = []string{"Ahmed Hassan", "IQ23FIQB004073628710001", "1990-04-01", "+9647500000000", "MALE"}

const personAnswer = `{"name":"Ahmed Hassan","iban":"IQ23FIQB004073628710001","dateOfBirth":"1990-04-01","phoneNumber":"+9647500000000","gender":"MALE"}`

var startedAnswer = httpclienttest.Text(`{
	"ssoAuthorizationCode": "` + loginCode + `",
	"qrCode": "data:image/png;base64,AAAA",
	"validUntil": "2026-12-23T12:15:00.000Z",
	"redirectionUrl": null,
	"personalAppLink": "https://personal.example",
	"businessAppLink": "https://business.example",
	"corporateAppLink": "https://corporate.example",
	"somethingNew": true
}`)

// attempt is what the handlers of one application got from the package.
type attempt struct {
	started *fib.StartedLogin
	person  *fib.Person
	err     error
}

// newLogin returns an application with only the login credentials, and routes
// that start and check a login. FIB's two login calls get the given answers.
func newLogin(t testing.TB, start, details httpclienttest.Answer, with ...laraveltest.Option) (*laraveltest.Client, *httpclienttest.Fake, *attempt) {
	t.Helper()

	got := &attempt{}
	routes := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Routes.Web = func(route *routing.Router, _ *config.Config) {
			answer := func(err error) *web.Response {
				got.err = err
				if err != nil {
					return web.Fail(err)
				}

				return web.Text("ok")
			}
			route.Get("/start", func(r *web.Request) *web.Response {
				started, err := fib.From(r).StartLogin(r)
				got.started = started

				return answer(err)
			})
			route.Get("/check", func(r *web.Request) *web.Response {
				person, err := fib.From(r).CheckLogin(r)
				got.person = person

				return answer(err)
			})
		}
	})
	app := newApp(t, fib.New(), append([]laraveltest.Option{routes, laraveltest.Env(map[string]string{
		"FIB_SSO_CLIENT_ID":     ssoClientID,
		"FIB_SSO_CLIENT_SECRET": ssoClientSecret,
	})}, with...)...)
	fake := httpclienttest.New(app).
		Respond("*/external/v1/sso", start).
		Respond("*/external/v1/sso/*", details).
		PreventStrayRequests()

	return app, fake, got
}

// waiting is a session with a login that waits for the customer.
func waiting(validUntil any) map[string]any {
	return map[string]any{loginKey: map[string]any{"code": loginCode, "valid_until": validUntil}}
}

func TestStartingALoginKeepsItsCodeInTheSession(t *testing.T) {
	t.Parallel()
	app, fake, got := newLogin(t, startedAnswer, httpclienttest.Status(500))

	app.Get("/start").AssertOK().AssertSessionHas(loginKey+".code", loginCode)

	validUntil := time.Date(2026, 12, 23, 12, 15, 0, 0, time.UTC)
	started := got.started
	if started == nil || started.ValidUntil == nil || !started.ValidUntil.Equal(validUntil) {
		t.Fatalf("got %+v, want it to expire at %s", started, validUntil)
	}
	want := fib.StartedLogin{
		QRCode:           "data:image/png;base64,AAAA",
		PersonalAppLink:  "https://personal.example",
		BusinessAppLink:  "https://business.example",
		CorporateAppLink: "https://corporate.example",
		ValidUntil:       started.ValidUntil,
	}
	if *started != want {
		t.Errorf("got %+v, want %+v", *started, want)
	}

	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte(ssoClientID+":"+ssoClientSecret))
	req := onlyCall(t, fake)
	if req.Method != http.MethodPost || req.URL != loginURL || len(req.Body) != 0 || !req.HasHeader("Authorization", basic) {
		t.Errorf("sent %s %s %q with %q", req.Method, req.URL, req.Body, req.Header.Get("Authorization"))
	}
}

func TestAStartedLoginWithoutAUsableCodeHasAnUnknownResult(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "<html>secret-body</html>", "{}", "[]", `{"ssoAuthorizationCode":7}`, `{"ssoAuthorizationCode":"../secret-body"}`} {
		app, fake, got := newLogin(t, httpclienttest.Text(body), httpclienttest.Status(500))

		app.Get("/start").AssertStatus(http.StatusBadGateway).AssertSessionMissing(loginKey)
		if _, is := errors.AsType[*fib.InvalidAnswerError](got.err); !is || !errors.Is(got.err, fib.ErrResultUnknown) || strings.Contains(everything(got.err), "secret-body") {
			t.Errorf("%q: got %s, want an InvalidAnswerError with an unknown result", body, everything(got.err))
		}
		assertSent(t, fake, 0, 1)
	}
}

func TestALoginStartsOnceAndItsDetailsMayBeAskedAgain(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		answer  httpclienttest.Answer
		reads   int
		unknown bool
	}{
		{"no answer", httpclienttest.FailedConnection(), 3, true},
		{"500", httpclienttest.Status(500), 3, true},
		{"503", httpclienttest.Status(503), 3, true},
		{"429", httpclienttest.Status(429), 3, false},
		{"401", httpclienttest.Status(401), 1, false},
		{"403", httpclienttest.Status(403), 1, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// The application's own client may repeat every request.
			eager := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
				options.HTTP = func(client *httpclient.Client) *httpclient.Client {
					return client.Retry(5, time.Millisecond)
				}
			})

			app, fake, got := newLogin(t, test.answer, test.answer, eager)
			app.Get("/start").AssertServerError()
			if got.err == nil || errors.Is(got.err, fib.ErrResultUnknown) != test.unknown {
				t.Errorf("start got %v, want unknown=%t", got.err, test.unknown)
			}
			assertSent(t, fake, 0, 1)

			app, fake, got = newLogin(t, test.answer, test.answer, eager)
			app.WithSession(waiting(nil)).Get("/check").AssertServerError().AssertSessionPresent(loginKey)
			if got.err == nil || errors.Is(got.err, fib.ErrResultUnknown) || errors.Is(got.err, fib.ErrLoginNotConfirmed) || errors.Is(got.err, fib.ErrNoLogin) {
				t.Errorf("check got %v, want a failure with a known result", got.err)
			}
			assertSent(t, fake, 0, test.reads)
		})
	}
}

func TestAConfirmedLoginGivesTheDetailsOnce(t *testing.T) {
	t.Parallel()
	app, fake, got := newLogin(t, startedAnswer, httpclienttest.Text(personAnswer))

	app.WithSession(waiting(nil)).Get("/check").AssertOK().AssertSessionMissing(loginKey)
	want := fib.Person{Name: personal[0], IBAN: personal[1], DateOfBirth: personal[2], PhoneNumber: personal[3], Gender: personal[4]}
	if got.person == nil || *got.person != want {
		t.Fatal("got other details than FIB's")
	}
	if req := onlyCall(t, fake); req.Method != http.MethodGet || req.URL != loginURL+"/"+loginCode+"/details" {
		t.Errorf("sent %s %s", req.Method, req.URL)
	}

	app.Get("/check")
	if got.person != nil || !errors.Is(got.err, fib.ErrNoLogin) {
		t.Errorf("the second check got %v, want ErrNoLogin", got.err)
	}
	fake.AssertSentCount(1)
}

func TestALoginGoesFromStartToConfirmed(t *testing.T) {
	t.Parallel()
	app, fake, got := newLogin(t, startedAnswer, httpclienttest.NewSequence(httpclienttest.Status(404), httpclienttest.Text(personAnswer)))
	app.TravelTo(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC))

	app.Get("/start").AssertOK()
	app.Get("/check")
	if got.person != nil || !errors.Is(got.err, fib.ErrLoginNotConfirmed) {
		t.Errorf("the first check got %v, want ErrLoginNotConfirmed", got.err)
	}
	app.Get("/check").AssertOK()
	if got.person == nil || got.person.IBAN != personal[1] {
		t.Error("the second check got no person")
	}
	fake.AssertSentCount(3)
}

func TestCheckReadsThePersonInFIBsAnswer(t *testing.T) {
	t.Parallel()
	iban := personal[1]

	for body, want := range map[string]fib.Person{
		`{"iban":"` + iban + `","Gender":"FEMALE"}`:                                               {IBAN: iban, Gender: "FEMALE"},
		`{"iban":"` + iban + `","gender":"MALE","Gender":"FEMALE"}`:                               {IBAN: iban, Gender: "MALE"},
		`{"iban":"` + iban + `","dateOfBirth":639000000,"phoneNumber":null,"gender":{},"new":[]}`: {IBAN: iban},
		`{"iban":"` + iban + `","dateOfBirth":"someday"}`:                                         {IBAN: iban, DateOfBirth: "someday"},
	} {
		app, _, got := newLogin(t, startedAnswer, httpclienttest.Text(body))
		app.WithSession(waiting(nil)).Get("/check").AssertOK()
		if got.person == nil || *got.person != want {
			t.Errorf("%s: got another person", body)
		}
	}
}

func TestALoginThatIsNotConfirmedStaysInTheSession(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]httpclienttest.Answer{
		"404":              httpclienttest.Status(404),
		"404 with details": httpclienttest.JSON(map[string]any{"errors": []any{}}).WithStatus(404),
		"202":              httpclienttest.Status(202),
		"202 with a body":  httpclienttest.Text(`{"status":"PENDING"}`).WithStatus(202),
		"204":              httpclienttest.Status(204),
		"empty":            httpclienttest.Status(200),
		"null":             httpclienttest.Text("null"),
		"no fields":        httpclienttest.Text("{}"),
		"null fields":      httpclienttest.Text(`{"name":null,"iban":null}`),
	} {
		app, fake, got := newLogin(t, startedAnswer, answer)
		app.WithSession(waiting(nil)).Get("/check").AssertSessionPresent(loginKey)
		if got.person != nil || !errors.Is(got.err, fib.ErrLoginNotConfirmed) {
			t.Errorf("%s: got %v, want ErrLoginNotConfirmed", name, got.err)
		}
		fake.AssertSentCount(1)
	}
}

func TestDetailsThatCannotBeTrustedAreAnError(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"<html>Ahmed Hassan</html>", "[]", personAnswer + "}", `{"name":"Ahmed Hassan"}`, `{"name":"Ahmed Hassan","iban":""}`, `{"name":"Ahmed Hassan","iban":7}`} {
		app, _, got := newLogin(t, startedAnswer, httpclienttest.Text(body))
		app.WithSession(waiting(nil)).Get("/check").AssertStatus(http.StatusBadGateway)
		if _, is := errors.AsType[*fib.InvalidAnswerError](got.err); !is || got.person != nil || strings.Contains(everything(got.err), "Ahmed") {
			t.Errorf("%s: got %s, want an InvalidAnswerError without the body", body, everything(got.err))
		}
	}
}

func TestALoginExpiresOnlyAfterFIBWasAsked(t *testing.T) {
	t.Parallel()
	validUntil := time.Date(2026, 12, 23, 12, 15, 0, 0, time.UTC)

	for _, test := range []struct {
		name   string
		now    time.Time
		answer httpclienttest.Answer
		want   error
	}{
		{"just before", validUntil.Add(-time.Second), httpclienttest.Status(404), fib.ErrLoginNotConfirmed},
		{"at the end", validUntil, httpclienttest.Status(404), fib.ErrNoLogin},
		{"confirmed at the last moment", validUntil.Add(time.Second), httpclienttest.Text(personAnswer), nil},
	} {
		app, fake, got := newLogin(t, startedAnswer, test.answer)
		app.TravelTo(test.now)
		res := app.WithSession(waiting(validUntil.Format(time.RFC3339))).Get("/check")

		if !errors.Is(got.err, test.want) || (got.person != nil) != (test.want == nil) {
			t.Errorf("%s: got %v, want %v", test.name, got.err, test.want)
		}
		if test.want == fib.ErrLoginNotConfirmed {
			res.AssertSessionPresent(loginKey)
		} else {
			res.AssertSessionMissing(loginKey)
		}
		fake.AssertSentCount(1)
	}
}

func TestTheLoginCodeNeverComesFromTheBrowser(t *testing.T) {
	t.Parallel()
	app, fake, got := newLogin(t, startedAnswer, httpclienttest.Text(personAnswer))

	for _, path := range []string{"/check", "/check?code=" + loginCode, "/check?fib_login=" + loginCode + "&fib_login.code=" + loginCode} {
		app.Get(path)
		if got.person != nil || !errors.Is(got.err, fib.ErrNoLogin) {
			t.Errorf("%s: got %v, want ErrNoLogin", path, got.err)
		}
	}
	fake.AssertNothingSent()
}

func TestACodeThatIsNotAnIDNeverLeavesTheApplication(t *testing.T) {
	t.Parallel()
	app, fake, got := newLogin(t, startedAnswer, httpclienttest.Text(personAnswer))

	app.WithSession(map[string]any{loginKey: map[string]any{"code": "../x"}}).Get("/check")
	if !errors.Is(got.err, fib.ErrNoLogin) {
		t.Errorf("got %v, want ErrNoLogin", got.err)
	}
	fake.AssertNothingSent()
}

func TestTheFirstLoginNamesItsOwnMissingVariables(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		env  map[string]string
		want []string
	}{
		{map[string]string{"FIB_SSO_CLIENT_ID": "", "FIB_SSO_CLIENT_SECRET": ""}, []string{"FIB_SSO_CLIENT_ID", "FIB_SSO_CLIENT_SECRET"}},
		{map[string]string{"FIB_SSO_CLIENT_SECRET": ""}, []string{"FIB_SSO_CLIENT_SECRET"}},
		{map[string]string{"FIB_SSO_CLIENT_ID": ""}, []string{"FIB_SSO_CLIENT_ID"}},
	} {
		// The payment credentials must not stand in for the login's.
		app, fake, got := newLogin(t, startedAnswer, httpclienttest.Text(personAnswer), credentials, laraveltest.Env(test.env))
		for _, path := range []string{"/start", "/check"} {
			app.WithSession(waiting(nil)).Get(path)
			missing, is := errors.AsType[*fib.MissingSettingsError](got.err)
			if !is || !slices.Equal(missing.Variables, test.want) {
				t.Errorf("%s got %v, want an error that names %v", path, got.err, test.want)
			}
		}
		fake.AssertNothingSent()
	}
}

func TestAPersonIsNeverPrintedOrEncoded(t *testing.T) {
	t.Parallel()
	person := &fib.Person{Name: personal[0], IBAN: personal[1], DateOfBirth: personal[2], PhoneNumber: personal[3], Gender: personal[4]}

	for _, value := range []any{person, *person, []fib.Person{*person}} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := fmt.Sprintf("%v %+v %#v %s %q %x %d", value, value, value, value, value, value, value) + string(encoded)
		for _, private := range personal {
			if strings.Contains(text, private) || strings.Contains(text, fmt.Sprintf("%x", private)) {
				t.Errorf("%T shows %q: %s", value, private, text)
			}
		}
	}
}

func TestALoginLogsNoSecretsOrCustomerData(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct{ start, details httpclienttest.Answer }{
		"confirmed":  {startedAnswer, httpclienttest.Text(personAnswer)},
		"failed":     {httpclienttest.Text(personAnswer).WithStatus(500), httpclienttest.Text(personAnswer).WithStatus(500)},
		"unreadable": {httpclienttest.Text(personAnswer + "}"), httpclienttest.Text(personAnswer + "}")},
		"no answer":  {httpclienttest.FailedConnection(), httpclienttest.FailedConnection()},
	} {
		var logged bytes.Buffer
		handler := slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})
		app, _, got := newLogin(t, test.start, test.details, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
			options.LogHandler = func(slog.Handler, *config.Env) (slog.Handler, error) { return handler, nil }
		}))

		shown := app.Get("/start").Body
		shown += app.WithSession(waiting(nil)).Get("/check").Body
		slog.New(handler).Info("Logged in.", "person", got.person, "error", got.err)

		if !strings.Contains(logged.String(), "https://fib-stage.fib.iq") {
			t.Errorf("%s: the calls weren't logged, so this test proves nothing:\n%s", name, &logged)
		}
		basic := base64.StdEncoding.EncodeToString([]byte(ssoClientID + ":" + ssoClientSecret))
		for _, private := range append([]string{loginCode, ssoClientID, ssoClientSecret, basic}, personal...) {
			if strings.Contains(logged.String()+shown, private) {
				t.Errorf("%s: shows %q:\n%s\n%s", name, private, &logged, shown)
			}
		}
	}
}

func TestALoginNeedsASession(t *testing.T) {
	t.Parallel()
	app, fake, _ := newLogin(t, startedAnswer, httpclienttest.Text(personAnswer), laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Routes.API = func(route *routing.Router, _ *config.Config) {
			route.Get("/start", func(r *web.Request) *web.Response {
				_, err := fib.From(r).StartLogin(r)

				return web.Fail(err)
			})
		}
	}))

	app.Get("/api/start").AssertServerError()
	fake.AssertNothingSent()
}
