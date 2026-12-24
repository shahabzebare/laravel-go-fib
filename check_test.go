package fib_test

import (
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	fib "github.com/shahabzebare/laravel-go-fib"
)

func TestCheckAcceptsWorkingCredentials(t *testing.T) {
	t.Parallel()
	_, app, fake := newFIB(t, ok)

	assertNoSecrets(app.Command("fib:check").
		AssertSuccessful().
		AssertOutputContains("Environment: stage").
		AssertOutputContains("Server: https://fib-stage.fib.iq").
		AssertErrorOutputContains("FIB accepted the credentials."))

	// The second check asks FIB again.
	app.Command("fib:check").AssertSuccessful()
	assertSent(t, fake, 2, 0)
}

func TestCheckUsesTheChosenServer(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ environment, address, want string }{
		{"dev", "", "https://fib-dev.fib.iq"},
		{"stage", "", "https://fib-stage.fib.iq"},
		{"production", "", "https://fib.prod.fib.iq"},
		{"stage", "https://fib.stage.fib.iq/", "https://fib.stage.fib.iq"},
	} {
		_, app, fake := newFIB(t, ok, laraveltest.Env(map[string]string{
			"FIB_ENVIRONMENT": test.environment,
			"FIB_BASE_URL":    test.address,
		}))

		app.Command("fib:check").
			AssertSuccessful().
			AssertOutputContains("Environment: " + test.environment).
			AssertOutputContains("Server: " + test.want)
		fake.AssertSent(func(req *httpclienttest.Request) bool {
			return req.URL == test.want+"/auth/realms/fib-online-shop/protocol/openid-connect/token"
		})
	}
}

func TestCheckReportsRefusedCredentials(t *testing.T) {
	t.Parallel()
	app := newApp(t, fib.New(), credentials)
	fake := httpclienttest.New(app).Respond("*/token", httpclienttest.JSON(map[string]string{
		"error":             "invalid_client",
		"error_description": "Wrong secret " + clientSecret,
	}).WithStatus(401))

	assertNoSecrets(app.Command("fib:check").
		AssertExitCode(1).
		AssertErrorOutputContains("invalid_client").
		AssertErrorOutputContains("FIB refused the credentials."))
	app.AssertNothingReported()
	fake.AssertSentCount(1)
}

func TestCheckDoesNotBlameTheCredentialsWhenFIBIsDown(t *testing.T) {
	t.Parallel()

	for _, answer := range []httpclienttest.Answer{httpclienttest.Status(503), httpclienttest.FailedConnection()} {
		app := newApp(t, fib.New(), credentials)
		fake := httpclienttest.New(app).Respond("*/token", answer)

		assertNoSecrets(app.Command("fib:check").
			AssertExitCode(1).
			AssertErrorOutputMissing("refused the credentials"))
		fake.AssertSentCount(3)
	}
}

func TestCheckNamesTheMissingVariables(t *testing.T) {
	t.Parallel()
	app := newApp(t, fib.New())
	fake := httpclienttest.New(app)

	app.Command("fib:check").
		AssertExitCode(1).
		AssertErrorOutputContains("FIB_CLIENT_ID and FIB_CLIENT_SECRET")
	fake.AssertNothingSent()
}

func assertNoSecrets(result *laraveltest.CommandResult) {
	for _, secret := range []string{clientSecret, clientID, "token-1"} {
		result.AssertOutputMissing(secret).AssertErrorOutputMissing(secret)
	}
}
