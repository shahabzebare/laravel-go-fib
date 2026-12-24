package fib_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/numeric"

	fib "github.com/shahabzebare/laravel-go-fib"
)

const payoutsURL = "https://fib-stage.fib.iq/protected/v1/payouts"

func TestCreatePayoutSendsExactlyTheFieldsWithAValue(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		payout fib.NewPayout
		want   string
	}{
		"every field": {
			fib.NewPayout{Amount: numeric.FromInt(5000), Currency: fib.CurrencyIQD, IBAN: testIBAN, Description: "Refund for order 1042"},
			`{"amount":{"amount":5000,"currency":"IQD"},"targetAccountIban":"IQ23FIQB004073628710001","description":"Refund for order 1042"}`,
		},
		"no description": {
			fib.NewPayout{Amount: numeric.MustParse("12.50"), Currency: fib.CurrencyUSD, IBAN: testIBAN},
			`{"amount":{"amount":12.5,"currency":"USD"},"targetAccountIban":"IQ23FIQB004073628710001"}`,
		},
		"zeros from a database column": {
			fib.NewPayout{Amount: numeric.MustParse("5000.00"), Currency: fib.CurrencyIQD, IBAN: testIBAN},
			`{"amount":{"amount":5000,"currency":"IQD"},"targetAccountIban":"IQ23FIQB004073628710001"}`,
		},
		"more digits than a float keeps": {
			fib.NewPayout{Amount: numeric.MustParse("90071992547409931.01"), Currency: fib.CurrencyEUR, IBAN: testIBAN},
			`{"amount":{"amount":90071992547409931.01,"currency":"EUR"},"targetAccountIban":"IQ23FIQB004073628710001"}`,
		},
		"an exponent": {
			fib.NewPayout{Amount: numeric.MustParse("1.5e3"), Currency: fib.CurrencyIQD, IBAN: testIBAN},
			`{"amount":{"amount":1500,"currency":"IQD"},"targetAccountIban":"IQ23FIQB004073628710001"}`,
		},
		"an IBAN with spaces": {
			fib.NewPayout{Amount: numeric.FromInt(1), Currency: fib.CurrencyIQD, IBAN: "IQ23 FIQB 0040 7362 8710 001"},
			`{"amount":{"amount":1,"currency":"IQD"},"targetAccountIban":"IQ23FIQB004073628710001"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, ok)

			created, err := client.CreatePayout(app.Context(), test.payout)
			if err != nil {
				t.Fatal(err)
			}
			if created.ID != payoutID {
				t.Errorf("got the ID %q", created.ID)
			}
			got := onlyCall(t, fake)
			if got.Method != http.MethodPost || got.URL != payoutsURL || string(got.Body) != test.want {
				t.Errorf("sent %s %s %s, want %s", got.Method, got.URL, got.Body, test.want)
			}
		})
	}
}

func TestInvalidPayoutsNeverLeaveTheApplication(t *testing.T) {
	t.Parallel()
	valid := fib.NewPayout{Amount: numeric.FromInt(5000), Currency: fib.CurrencyIQD, IBAN: testIBAN}

	type change = func(*fib.NewPayout)
	iban := func(iban string) change { return func(p *fib.NewPayout) { p.IBAN = iban } }
	for name, test := range map[string]struct {
		change change
		field  string
	}{
		"no amount":            {func(p *fib.NewPayout) { p.Amount = numeric.Decimal{} }, "amount"},
		"a negative amount":    {func(p *fib.NewPayout) { p.Amount = numeric.MustParse("-0.01") }, "amount"},
		"no currency":          {func(p *fib.NewPayout) { p.Currency = "" }, "currency"},
		"no IBAN":              {iban(""), "IBAN"},
		"a wrong digit":        {iban("IQ23FIQB004073628710002"), "IBAN"},
		"two swapped digits":   {iban("IQ23FIQB004073628170001"), "IBAN"},
		"a missing digit":      {iban("IQ23FIQB00407362871000"), "IBAN"},
		"small letters":        {iban("iq23fiqb004073628710001"), "IBAN"},
		"another character":    {iban("IQ23FIQB00407362871000١"), "IBAN"},
		"a line break":         {iban(testIBAN + "\n"), "IBAN"},
		"Iraqi and too long":   {iban("IQ96FIQB0040736287100012"), "IBAN"},
		"only the check works": {iban("IQ01"), "IBAN"},
	} {
		client, app, fake := newFIB(t, ok)
		payout := valid
		test.change(&payout)

		_, err := client.CreatePayout(app.Context(), payout)
		invalid, is := errors.AsType[*fib.InvalidInputError](err)
		if !is || invalid.Field != test.field || errors.Is(err, fib.ErrResultUnknown) {
			t.Errorf("%s: got %v, want an InvalidInputError for the %s", name, err, test.field)
		}
		if payout.IBAN != "" && strings.Contains(everything(err), payout.IBAN) {
			t.Errorf("%s: the error quotes the IBAN: %v", name, err)
		}
		fake.AssertNothingSent()
	}
}

func TestIBANsFromOtherCountriesAreAccepted(t *testing.T) {
	t.Parallel()

	// These are the examples of the IBAN registry.
	for _, iban := range []string{"GB29NWBK60161331926819", "DE89370400440532013000", "NO9386011117947", "MT84MALT011000012345MTLCAST001S"} {
		client, app, _ := newFIB(t, ok)
		if _, err := client.CreatePayout(app.Context(), fib.NewPayout{Amount: numeric.FromInt(1), Currency: fib.CurrencyEUR, IBAN: iban}); err != nil {
			t.Errorf("%s: got %v", iban, err)
		}
	}
}

func TestACreatedPayoutWithoutAUsableIDHasAnUnknownResult(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "<html>secret-body</html>", "{}", "[]", `{"payoutId":7}`, `{"payoutId":"../secret-body"}`} {
		client, app, fake := newFIB(t, httpclienttest.Text(body))

		err := writes["create payout"](app.Context(), client)
		if _, is := errors.AsType[*fib.InvalidAnswerError](err); !is || !errors.Is(err, fib.ErrResultUnknown) || strings.Contains(everything(err), "secret-body") {
			t.Errorf("%q: got %s, want an InvalidAnswerError with an unknown result", body, everything(err))
		}
		assertSent(t, fake, 1, 1)
	}
}

func TestAuthorizeSendsNoBody(t *testing.T) {
	t.Parallel()
	client, app, fake := newFIB(t, httpclienttest.Status(200))

	if err := client.AuthorizePayout(app.Context(), payoutID); err != nil {
		t.Fatal(err)
	}
	if got := onlyCall(t, fake); got.Method != http.MethodPost || got.URL != payoutsURL+"/"+payoutID+"/authorize" || len(got.Body) != 0 {
		t.Errorf("sent %s %s %q", got.Method, got.URL, got.Body)
	}
}

func TestCheckPayoutReadsFIBsAnswer(t *testing.T) {
	t.Parallel()
	date := new(time.Date(2026, 12, 23, 12, 5, 0, 0, time.UTC))
	amount := func(text string) *numeric.Decimal { return new(numeric.MustParse(text)) }

	for name, test := range map[string]struct {
		body string
		want fib.Payout
	}{
		"created": {
			`{"payoutId":"` + payoutID + `","status":"CREATED","amount":{"amount":5000,"currency":"IQD"},"targetAccountIban":"` + testIBAN + `","description":"Refund","authorizedAt":null,"failedAt":null}`,
			fib.Payout{Status: fib.PayoutCreated, Amount: amount("5000"), Currency: fib.CurrencyIQD, IBAN: testIBAN, Description: "Refund"},
		},
		"authorized, with text": {
			`{"status":"AUTHORIZED","amount":{"amount":"12.50","currency":"USD"},"authorizedAt":"2026-12-23T12:05:00.000Z"}`,
			fib.Payout{Status: fib.PayoutAuthorized, Amount: amount("12.50"), Currency: fib.CurrencyUSD, AuthorizedAt: date},
		},
		"authorized, with Unix seconds": {
			`{"status":"AUTHORIZED","amount":{"amount":90071992547409931.01,"currency":"IQD"},"authorizedAt":1798027500}`,
			fib.Payout{Status: fib.PayoutAuthorized, Amount: amount("90071992547409931.01"), Currency: fib.CurrencyIQD, AuthorizedAt: date},
		},
		"failed": {
			`{"status":"FAILED","amount":{"amount":5000,"currency":"IQD"},"failedAt":1798027500.123456789,"failureReason":"Closed account"}`,
			fib.Payout{Status: fib.PayoutFailed, Amount: amount("5000"), Currency: fib.CurrencyIQD, FailedAt: date, FailureReason: "Closed account"},
		},
		"odd fields": {
			`{"status":"authorized?","amount":{"amount":"many","currency":7},"targetAccountIban":{},"description":[],"authorizedAt":"yesterday","failedAt":1798027500000,"failureReason":4}`,
			fib.Payout{Status: "authorized?"},
		},
		"another odd amount": {
			`{"status":"SENT","amount":5000,"authorizedAt":0,"failedAt":-5}`,
			fib.Payout{Status: "SENT"},
		},
		"only a status": {`{"status":"CREATED"}`, fib.Payout{Status: fib.PayoutCreated}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, httpclienttest.Text(test.body))

			got, err := client.CheckPayout(app.Context(), payoutID)
			if err != nil {
				t.Fatal(err)
			}
			if (got.Amount == nil) != (test.want.Amount == nil) || got.Amount != nil && got.Amount.String() != test.want.Amount.String() {
				t.Errorf("got the amount %v, want %v", got.Amount, test.want.Amount)
			}
			test.want.ID, test.want.Amount = payoutID, got.Amount
			if !reflect.DeepEqual(got, &test.want) {
				// The payout hides these fields when it's printed.
				t.Errorf("got %v %q %q %q %v %v, want %v %q %q %q %v %v",
					got, got.IBAN, got.Description, got.FailureReason, got.AuthorizedAt, got.FailedAt,
					test.want, test.want.IBAN, test.want.Description, test.want.FailureReason, test.want.AuthorizedAt, test.want.FailedAt)
			}
			if got.Status == fib.PayoutAuthorized != strings.HasPrefix(name, "authorized") {
				t.Errorf("%s counts as paid out=%t", got.Status, got.Status == fib.PayoutAuthorized)
			}
			if req := onlyCall(t, fake); req.Method != http.MethodGet || req.URL != payoutsURL+"/"+payoutID {
				t.Errorf("sent %s %s", req.Method, req.URL)
			}
		})
	}
}

func TestAPayoutAnswerWithoutAStatusIsAnError(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "<html>", "{}", "null", `{"status":7}`, `{"status":""}`, `{"amount":{"amount":5000,"currency":"IQD"}}`} {
		client, app, _ := newFIB(t, httpclienttest.Text(body))

		payout, err := client.CheckPayout(app.Context(), payoutID)
		if _, is := errors.AsType[*fib.InvalidAnswerError](err); !is || payout != nil || errors.Is(err, fib.ErrResultUnknown) {
			t.Errorf("%q: got %v and %v, want an InvalidAnswerError", body, payout, err)
		}
	}
}

func TestInvalidPayoutIDsNeverLeaveTheApplication(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "../x", "a/b", "a\n", "%2e%2e", "ڕ", strings.Repeat("a", 129)} {
		client, app, fake := newFIB(t, ok)
		_, checked := client.CheckPayout(app.Context(), id)

		for _, err := range []error{checked, client.AuthorizePayout(app.Context(), id)} {
			if invalid, is := errors.AsType[*fib.InvalidInputError](err); !is || invalid.Field != "payout ID" {
				t.Errorf("%q: got %v, want an InvalidInputError for the payout ID", id, err)
			}
		}
		fake.AssertNothingSent()
	}
}

func TestTheReceiverIsNeverPrintedEncodedOrLogged(t *testing.T) {
	t.Parallel()
	const reason = "Ahmed Hassan closed the account"
	answer := `{"status":"FAILED","amount":{"amount":5000,"currency":"IQD"},"targetAccountIban":"` + testIBAN + `","failureReason":"` + reason + `"}`

	var logged bytes.Buffer
	handler := slog.NewJSONHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})
	client, app, _ := newFIB(t, httpclienttest.Text(answer), laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.LogHandler = func(slog.Handler, *config.Env) (slog.Handler, error) { return handler, nil }
	}))
	payout, err := client.CheckPayout(app.Context(), payoutID)
	if err != nil {
		t.Fatal(err)
	}
	created := fib.NewPayout{Amount: numeric.FromInt(5000), Currency: fib.CurrencyIQD, IBAN: testIBAN}
	_, err = client.CreatePayout(app.Context(), created)

	for _, value := range []any{payout, *payout, []fib.Payout{*payout}, created, &created} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		slog.New(handler).Info("A payout.", "payout", value)
		fmt.Fprintf(&logged, "%v %+v %#v %s %q %x %d %s\n", value, value, value, value, value, value, value, encoded)
	}
	logged.WriteString(everything(err))

	if !strings.Contains(logged.String(), payoutsURL) {
		t.Errorf("the calls weren't logged, so this test proves nothing:\n%s", &logged)
	}
	for _, private := range []string{testIBAN, reason, clientSecret, "token-1"} {
		if strings.Contains(logged.String(), private) || strings.Contains(logged.String(), fmt.Sprintf("%x", private)) {
			t.Errorf("shows %q:\n%s", private, &logged)
		}
	}
}
