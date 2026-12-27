# Testing

## Test your application

Fake FIB with Laravel's own HTTP fake, so your tests never contact FIB. Set the `FIB_` variables for the test too, because an application reads your real `.env` in its tests:

```go
package feature_test

import (
	"testing"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestACustomerCanPay(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"FIB_CLIENT_ID":     "test",
		"FIB_CLIENT_SECRET": "test",
		"FIB_ENVIRONMENT":   "stage",
		"FIB_BASE_URL":      "",
	}))
	httpclienttest.New(client).
		Respond("*/openid-connect/token", httpclienttest.JSON(map[string]any{
			"access_token": "test",
			"expires_in":   60,
		})).
		Respond("*/protected/v1/payments", httpclienttest.JSON(map[string]any{
			"paymentId":    "payment-1",
			"readableCode": "S3LE-NZ2S-ZNGF",
		})).
		Respond("*/protected/v1/payments/payment-1/status", httpclienttest.JSON(map[string]any{
			"status": "PAID",
			"amount": map[string]any{"amount": 5000, "currency": "IQD"},
		})).
		PreventStrayRequests()

	// ...
}
```

`PreventStrayRequests` fails a request that no fake answers, so a test can't reach FIB by accident.

With that fake in place, send your application a callback as FIB would, and check what your listener did:

```go
client.PostJSON("/fib/callback", map[string]any{"id": "payment-1", "status": "PAID"}).AssertAccepted()
client.AssertDatabaseHas("orders", db.Values{"payment_id": "payment-1", "status": "paid"})
```

To check only that the event was sent, call `eventtest.New(client)` first, and then `AssertDispatched[fib.PaymentUpdated]()` on what it returns. Your listeners don't run in that test.

To test a login, set `FIB_SSO_CLIENT_ID` and `FIB_SSO_CLIENT_SECRET` in the same way, and fake its two calls:

```go
httpclienttest.New(client).
	Respond("*/external/v1/sso", httpclienttest.JSON(map[string]any{
		"ssoAuthorizationCode": "E123ABC123AB",
	})).
	Respond("*/external/v1/sso/*/details", httpclienttest.NewSequence(
		httpclienttest.Status(404),
		httpclienttest.JSON(map[string]any{
			"name": "Test Person",
			"iban": "IQ23FIQB004073628710001",
		}),
	)).
	PreventStrayRequests()

client.Post("/login/fib", nil).AssertOK()
client.Get("/login/fib/check").AssertAccepted()
client.Get("/login/fib/check").AssertNoContent()
client.AssertDatabaseHas("users", db.Values{"iban": "IQ23FIQB004073628710001"})
```

To test a payout, fake its three calls:

```go
httpclienttest.New(client).
	Respond("*/openid-connect/token", httpclienttest.JSON(map[string]any{
		"access_token": "test",
		"expires_in":   60,
	})).
	Respond("*/protected/v1/payouts", httpclienttest.JSON(map[string]any{
		"payoutId": "payout-1",
	})).
	Respond("*/protected/v1/payouts/payout-1/authorize", httpclienttest.Status(200)).
	Respond("*/protected/v1/payouts/payout-1", httpclienttest.JSON(map[string]any{
		"status": "AUTHORIZED",
		"amount": map[string]any{"amount": 5000, "currency": "IQD"},
	})).
	PreventStrayRequests()
```

Test an unknown result too: answer the authorize call with `httpclienttest.Status(503)`, and check that your application doesn't send it again.

## Develop with a tunnel

FIB can't reach your own computer, so use a tunnel, such as ngrok or Cloudflare Tunnel, that gives it a public address. Put that address and the callback path in `.env`:

```ini
FIB_CALLBACK_URL=https://your-tunnel.example/fib/callback
```

FIB gets the address when you create a payment, so a payment from before the change keeps the old one. Without a tunnel, use `SyncPayment` to get the event.
