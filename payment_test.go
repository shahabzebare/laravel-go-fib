package fib_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	fib "github.com/shahabzebare/laravel-go-fib"
)

const paymentsURL = "https://fib-stage.fib.iq/protected/v1/payments"

func TestCreateSendsExactlyTheFieldsWithAValue(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		payment fib.NewPayment
		want    string
	}{
		"only the amount": {
			fib.NewPayment{Amount: 5000},
			`{"monetaryValue":{"amount":5000,"currency":"IQD"},"statusCallbackUrl":"https://shop.example/fib/callback"}`,
		},
		"every field": {
			fib.NewPayment{
				Amount:        5000,
				Description:   "Order #1042",
				RedirectURI:   "https://shop.example/orders/1042",
				ExpiresIn:     15 * time.Minute,
				RefundableFor: 7 * 24 * time.Hour,
				ExtraData:     []fib.ExtraData{{Key: "order_id", Value: "1042"}},
				Category:      fib.CategoryEcommerce,
			},
			`{"monetaryValue":{"amount":5000,"currency":"IQD"},"statusCallbackUrl":"https://shop.example/fib/callback","description":"Order #1042","redirectUri":"https://shop.example/orders/1042","expiresIn":"PT15M","refundableFor":"PT168H","extraData":[{"key":"order_id","value":"1042"}],"category":"ECOMMERCE"}`,
		},
		"a large amount": {
			fib.NewPayment{Amount: math.MaxInt64},
			`{"monetaryValue":{"amount":9223372036854775807,"currency":"IQD"},"statusCallbackUrl":"https://shop.example/fib/callback"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, ok, laraveltest.Env(map[string]string{"APP_URL": "https://shop.example"}))

			if _, err := client.CreatePayment(app.Context(), test.payment); err != nil {
				t.Fatal(err)
			}
			got := onlyCall(t, fake)
			if got.Method != http.MethodPost || got.URL != paymentsURL || string(got.Body) != test.want {
				t.Errorf("sent %s %s %s, want %s", got.Method, got.URL, got.Body, test.want)
			}
		})
	}
}

func TestDurationsAreSentAsISO8601(t *testing.T) {
	t.Parallel()

	for duration, want := range map[time.Duration]string{
		time.Second:             "PT1S",
		90 * time.Second:        "PT1M30S",
		time.Hour + time.Second: "PT1H1S",
		48 * time.Hour:          "PT48H",
	} {
		client, app, fake := newFIB(t, ok)
		if _, err := client.CreatePayment(app.Context(), fib.NewPayment{Amount: 1, ExpiresIn: duration, RefundableFor: duration}); err != nil {
			t.Fatal(err)
		}
		if data := onlyCall(t, fake).Data(); data["expiresIn"] != want || data["refundableFor"] != want {
			t.Errorf("%s: sent %v, want %s", duration, data, want)
		}
	}
}

func TestCreateReturnsWhatTheCustomerNeeds(t *testing.T) {
	t.Parallel()
	client, app, _ := newFIB(t, httpclienttest.Text(`{
		"paymentId": "`+paymentID+`",
		"readableCode": "S3LE-NZ2S-ZNGF",
		"qrCode": "data:image/png;base64,AAAA",
		"validUntil": "2026-12-23T12:15:00.000Z",
		"personalAppLink": "https://personal.example",
		"businessAppLink": "https://business.example",
		"corporateAppLink": "https://corporate.example",
		"somethingNew": true
	}`).WithStatus(202))

	got, err := client.CreatePayment(app.Context(), fib.NewPayment{Amount: 5000})
	if err != nil {
		t.Fatal(err)
	}
	want := &fib.CreatedPayment{
		ID:               paymentID,
		ReadableCode:     "S3LE-NZ2S-ZNGF",
		QRCode:           "data:image/png;base64,AAAA",
		PersonalAppLink:  "https://personal.example",
		BusinessAppLink:  "https://business.example",
		CorporateAppLink: "https://corporate.example",
		ValidUntil:       new(time.Date(2026, 12, 23, 12, 15, 0, 0, time.UTC)),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestACreatedPaymentWithoutAUsableIDHasAnUnknownResult(t *testing.T) {
	t.Parallel()

	for _, body := range []string{"", "<html>secret-body</html>", "{}", "[]", `{"paymentId":7}`, `{"paymentId":"../secret-body"}`} {
		client, app, fake := newFIB(t, httpclienttest.Text(body))

		_, err := client.CreatePayment(app.Context(), fib.NewPayment{Amount: 5000})
		if _, is := errors.AsType[*fib.InvalidAnswerError](err); !is || !errors.Is(err, fib.ErrResultUnknown) || strings.Contains(everything(err), "secret-body") {
			t.Errorf("%q: got %s, want an InvalidAnswerError with an unknown result", body, everything(err))
		}
		assertSent(t, fake, 1, 1)
	}
}

func TestInvalidPaymentsNeverLeaveTheApplication(t *testing.T) {
	t.Parallel()

	for field, payment := range map[string]fib.NewPayment{
		"amount":                 {},
		"amount ":                {Amount: -1},
		"description":            {Amount: 1, Description: strings.Repeat("ڕ", 51)},
		"ExpiresIn duration":     {Amount: 1, ExpiresIn: -time.Minute},
		"RefundableFor duration": {Amount: 1, RefundableFor: 1500 * time.Millisecond},
	} {
		client, app, fake := newFIB(t, ok)

		_, err := client.CreatePayment(app.Context(), payment)
		if invalid, is := errors.AsType[*fib.InvalidInputError](err); !is || invalid.Field != strings.TrimSpace(field) || errors.Is(err, fib.ErrResultUnknown) {
			t.Errorf("got %v, want an InvalidInputError for the %s", err, field)
		}
		fake.AssertNothingSent()
	}
}

func TestFiftyKurdishCharactersAreAccepted(t *testing.T) {
	t.Parallel()
	client, app, fake := newFIB(t, ok)
	description := strings.Repeat("ڕێگە ", 10)

	if _, err := client.CreatePayment(app.Context(), fib.NewPayment{Amount: 1, Description: description}); err != nil {
		t.Fatal(err)
	}
	if got := onlyCall(t, fake).Data()["description"]; got != description {
		t.Errorf("sent %q, want %q", got, description)
	}
}

func TestTheCallbackAddressIgnoresTheVisitorsHost(t *testing.T) {
	t.Parallel()
	_, app, fake := newFIB(t, ok,
		laraveltest.Env(map[string]string{"APP_URL": "https://shop.example"}),
		laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
			options.Routes.Web = func(route *routing.Router, _ *config.Config) {
				route.Get("/pay", func(r *web.Request) *web.Response {
					if _, err := fib.From(r).CreatePayment(r, fib.NewPayment{Amount: 5000}); err != nil {
						return web.Fail(err)
					}

					return web.Text("host " + r.Host)
				})
			}
		}))

	app.Get("https://evil.example/pay").AssertOK().AssertSee("host evil.example")
	if got := onlyCall(t, fake).Data()["statusCallbackUrl"]; got != "https://shop.example/fib/callback" {
		t.Errorf("sent the callback address %q", got)
	}
}

func TestCheckReadsFIBsAnswer(t *testing.T) {
	t.Parallel()
	paidAt := new(time.Date(2026, 12, 23, 12, 5, 0, 0, time.UTC))

	for name, test := range map[string]struct {
		body string
		want fib.Payment
	}{
		"unpaid": {
			`{"status":"UNPAID","amount":{"amount":5000,"currency":"IQD"},"paidAt":null,"declinedAt":null,"decliningReason":null,"paidBy":null,"validUntil":"2026-12-23T12:05:00Z"}`,
			fib.Payment{Status: fib.StatusUnpaid, Amount: 5000, ValidUntil: paidAt},
		},
		"paid": {
			`{"status":"PAID","amount":{"amount":"5000.00","currency":"IQD"},"paidAt":"2026-12-23T12:05:00.000Z","paidBy":{"name":"Ahmed Hassan","iban":"IQ23FIQB004073628710001"}}`,
			fib.Payment{Status: fib.StatusPaid, Amount: 5000, PaidAt: paidAt, PaidBy: &fib.Payer{Name: "Ahmed Hassan", IBAN: "IQ23FIQB004073628710001"}},
		},
		"paid with a capital IBAN": {
			`{"status":"PAID","amount":{"amount":5000,"currency":"IQD"},"paidBy":{"name":"Ahmed Hassan","IBAN":"IQ23FIQB004073628710001"}}`,
			fib.Payment{Status: fib.StatusPaid, Amount: 5000, PaidBy: &fib.Payer{Name: "Ahmed Hassan", IBAN: "IQ23FIQB004073628710001"}},
		},
		"declined": {
			`{"status":"DECLINED","amount":{"amount":5000,"currency":"IQD"},"declinedAt":"2026-12-23T12:05:00Z","decliningReason":"PAYMENT_EXPIRATION"}`,
			fib.Payment{Status: fib.StatusDeclined, Amount: 5000, DeclinedAt: paidAt, DecliningReason: fib.DeclinedByExpiration},
		},
		"odd fields": {
			`{"status":"paid?","amount":{"amount":5000,"currency":"IQD"},"paidAt":"yesterday","declinedAt":1766491500,"decliningReason":{},"validUntil":[],"paidBy":"someone"}`,
			fib.Payment{Status: "paid?", Amount: 5000},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, app, fake := newFIB(t, httpclienttest.Text(test.body))

			got, err := client.CheckPayment(app.Context(), paymentID)
			if err != nil {
				t.Fatal(err)
			}
			test.want.ID = paymentID
			if !reflect.DeepEqual(got, &test.want) {
				t.Errorf("got %+v, want %+v", got, &test.want)
			}
			if got.Status == fib.StatusPaid != strings.HasPrefix(name, "paid") {
				t.Errorf("%s counts as paid=%t", got.Status, got.Status == fib.StatusPaid)
			}
			if req := onlyCall(t, fake); req.Method != http.MethodGet || req.URL != paymentsURL+"/"+paymentID+"/status" {
				t.Errorf("sent %s %s", req.Method, req.URL)
			}
		})
	}
}

func TestAStatusAnswerWithoutAStatusOrAnAmountInDinarsIsAnError(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		"", "<html>", "{}", "null",
		`{"amount":{"amount":5000,"currency":"IQD"}}`,
		`{"status":7,"amount":{"amount":5000,"currency":"IQD"}}`,
		`{"status":"PAID"}`,
		`{"status":"PAID","amount":null}`,
		`{"status":"PAID","amount":{"currency":"IQD"}}`,
		`{"status":"PAID","amount":{"amount":5000}}`,
		`{"status":"PAID","amount":{"amount":5000,"currency":"USD"}}`,
		`{"status":"PAID","amount":{"amount":5000.5,"currency":"IQD"}}`,
		`{"status":"PAID","amount":{"amount":-5000,"currency":"IQD"}}`,
		`{"status":"PAID","amount":{"amount":"many","currency":"IQD"}}`,
		`{"status":"PAID","amount":{"amount":99999999999999999999,"currency":"IQD"}}`,
	} {
		client, app, _ := newFIB(t, httpclienttest.Text(body))

		payment, err := client.CheckPayment(app.Context(), paymentID)
		if _, is := errors.AsType[*fib.InvalidAnswerError](err); !is || payment != nil || errors.Is(err, fib.ErrResultUnknown) {
			t.Errorf("%q: got %+v and %v, want an InvalidAnswerError", body, payment, err)
		}
	}
}

func TestCancelAndRefundSendNoBody(t *testing.T) {
	t.Parallel()

	for name, status := range map[string]int{"cancel": 204, "refund": 202} {
		client, app, fake := newFIB(t, httpclienttest.Status(status))

		if err := writes[name](app.Context(), client); err != nil {
			t.Fatal(err)
		}
		if got := onlyCall(t, fake); got.Method != http.MethodPost || got.URL != paymentsURL+"/"+paymentID+"/"+name || len(got.Body) != 0 {
			t.Errorf("sent %s %s %q", got.Method, got.URL, got.Body)
		}
	}
}

func TestInvalidIDsNeverLeaveTheApplication(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "../x", "a/b", "a b", "a\n", "a?b", "%2e%2e", "ڕ", strings.Repeat("a", 129)} {
		client, app, fake := newFIB(t, ok)
		_, checked := client.CheckPayment(app.Context(), id)

		for _, err := range []error{checked, client.CancelPayment(app.Context(), id), client.RefundPayment(app.Context(), id)} {
			if invalid, is := errors.AsType[*fib.InvalidInputError](err); !is || invalid.Field != "payment ID" {
				t.Errorf("%q: got %v, want an InvalidInputError for the payment ID", id, err)
			}
		}
		fake.AssertNothingSent()
	}

	client, app, _ := newFIB(t, ok)
	if _, err := client.CheckPayment(app.Context(), strings.Repeat("aZ_-", 32)); err != nil {
		t.Errorf("an ID of 128 characters got %v", err)
	}
}

func TestThePayerIsNeverPrintedOrEncoded(t *testing.T) {
	t.Parallel()
	payer := &fib.Payer{Name: "Ahmed Hassan", IBAN: "IQ23FIQB004073628710001"}
	payment := &fib.Payment{ID: paymentID, Status: fib.StatusPaid, Amount: 5000, PaidBy: payer}

	for _, value := range []any{payer, *payer, payment, *payment} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := fmt.Sprintf("%v %+v %#v %s %q %x %d", value, value, value, value, value, value, value) + string(encoded)
		if strings.Contains(text, "Ahmed") || strings.Contains(text, "IQ23") || strings.Contains(text, fmt.Sprintf("%x", "Ahmed")) {
			t.Errorf("%T shows the payer: %s", value, text)
		}
	}
}

// onlyCall returns the one request that wasn't for a token.
func onlyCall(t testing.TB, fake *httpclienttest.Fake) *httpclienttest.Request {
	t.Helper()

	var calls []*httpclienttest.Request
	for _, req := range fake.Sent() {
		if !strings.HasSuffix(req.URL, "/token") {
			calls = append(calls, req)
		}
	}
	if len(calls) != 1 {
		t.Fatalf("sent %d calls, want 1", len(calls))
	}

	return calls[0]
}
