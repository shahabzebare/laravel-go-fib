# FIB for Laravel Go

A package that connects [Laravel Go](https://laravel.com/go/docs) applications to the First Iraqi Bank (FIB) API. It's unofficial: FIB didn't make it and doesn't endorse it.

> [!WARNING]
> This package is under construction. It can create, check, cancel and refund payments, but it doesn't receive FIB's callbacks yet, and there's no release.

## Planned

| Version | What it adds |
| --- | --- |
| 0.1 | Receive FIB's callbacks, and tell your application when a payment changes |
| 0.2 | Login with FIB |
| 0.3 | Payouts, marked experimental |

## Install

You need Go 1.27 or newer and a Laravel Go application. There's no release yet, so add the newest commit of the module:

```shell
go get github.com/shahabzebare/laravel-go-fib@main
```

Then list the package in `bootstrap/app.go`:

```go
package bootstrap

import (
	fib "github.com/shahabzebare/laravel-go-fib"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{fib.New()},
		// ...
	}
}
```

### With a coding agent

The package comes with an [Agent Skill](https://agentskills.io) that installs it, adds the settings and checks the result. Paste this prompt into your coding agent, in your application's directory:

```text
Download https://raw.githubusercontent.com/shahabzebare/laravel-go-fib/main/.agents/skills/installing-laravel-go-fib/SKILL.md into .agents/skills/installing-laravel-go-fib/SKILL.md, list `installing-laravel-go-fib` under the Skills section of AGENTS.md if it isn't already there, and then follow that skill to install laravel-go-fib in this application.
```

The agent leaves the credentials empty. Fill them in yourself in `.env`, and never paste them into a chat.

### Update

`go.mod` keeps the commit you installed. To move to the newest one:

```shell
go get github.com/shahabzebare/laravel-go-fib@main
go mod tidy
```

## Settings

Put the credentials you got from FIB in `.env`:

```ini
FIB_CLIENT_ID=your-client-id
FIB_CLIENT_SECRET=your-client-secret
```

These are all the settings:

| Variable | Default | Meaning |
| --- | --- | --- |
| `FIB_CLIENT_ID`, `FIB_CLIENT_SECRET` | none | Your payment credentials from FIB |
| `FIB_ENVIRONMENT` | `stage` | `dev`, `stage` or `production` |
| `FIB_BASE_URL` | none | Replaces the server address. It must use https, except on localhost |
| `FIB_CALLBACK_PATH` | `/fib/callback` | Where your application will receive FIB's callbacks |
| `FIB_CALLBACK_URL` | `APP_URL` and the path | The full public address of that path, such as a tunnel's while you develop |

The package sends the callback address to FIB with each payment. It comes from your settings and never from a request, so a visitor can't redirect FIB's callbacks. The route that receives them isn't built yet, so for now FIB gets a `404` there.

Your application starts without credentials, and the first call to FIB then returns an error that names the missing variable. A wrong value, such as an unknown environment, stops the application at startup.

FIB gives two addresses for its stage server. The package uses the one in FIB's own SDK, `https://fib-stage.fib.iq`. If it doesn't work for you, try the one in FIB's docs:

```ini
FIB_BASE_URL=https://fib.stage.fib.iq
```

To change a setting in code, pass `fib.New` a function. It runs after the package has read the environment:

```go
fib.New(func(cfg *fib.Config) {
	cfg.Environment = fib.Production
})
```

## Check your credentials

```shell
laravel fib:check
```

The command shows which FIB server your application uses, and asks FIB for a token to find out if the credentials work. It never shows the credentials. When the check fails, it says why and exits with status 1.

## Take a payment

Create the payment, save its ID with the order, and show the customer how to pay:

```go
package payments

import (
	"html/template"
	"time"

	fib "github.com/shahabzebare/laravel-go-fib"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	payment, err := fib.From(r).CreatePayment(r, fib.NewPayment{
		Amount:      5000,
		Description: "Order #1042",
		ExpiresIn:   15 * time.Minute,
	})
	if err != nil {
		return web.Fail(err)
	}

	// Save payment.ID with the order here.

	return web.View("pay", map[string]any{
		"QRCode":       template.URL(payment.QRCode),
		"ReadableCode": payment.ReadableCode,
		"AppLink":      payment.PersonalAppLink,
	})
}
```

```html
<!-- resources/views/pay.html -->

<img src="{{.QRCode}}" alt="Scan this code with the FIB app">
<p>Or type this code into the FIB app: {{.ReadableCode}}</p>
<a href="{{.AppLink}}">Open the FIB app</a>
```

`QRCode` is an image as a data URL. Go's templates block those, so wrap it in `template.URL` as above. `BusinessAppLink` and `CorporateAppLink` open FIB's other two apps, and `ValidUntil` is when the payment expires.

These are the fields of `fib.NewPayment`. Only `Amount` is required:

| Field | Meaning |
| --- | --- |
| `Amount` | Whole Iraqi dinars, as an integer |
| `Description` | What the customer sees in the FIB app, up to 50 characters. A longer text is an error |
| `RedirectURI` | Where the customer goes after paying |
| `ExpiresIn` | How long the payment can be paid |
| `RefundableFor` | How long the payment can be refunded |
| `ExtraData` | A list of your own keys and values |
| `Category` | The kind of payment, such as `fib.CategoryEcommerce`. FIB doesn't document it |

FIB has limits of its own, such as for the shortest `ExpiresIn`. The package doesn't guess them: FIB refuses the payment, and you get its answer as an `*fib.APIError`.

## Check a payment

```go
payment, err := fib.From(r).CheckPayment(r, order.PaymentID)
if err != nil {
	return web.Fail(err)
}

if payment.Status == fib.StatusPaid && payment.Amount == order.Total {
	// Mark the order as paid.
}
```

| Status | Meaning |
| --- | --- |
| `fib.StatusUnpaid` | The customer hasn't paid yet |
| `fib.StatusPaid` | The customer paid |
| `fib.StatusDeclined` | The payment failed, expired or was canceled. `DecliningReason` says which |
| `fib.StatusRefundRequested` | FIB accepted a refund and is working on it |
| `fib.StatusRefunded` | The money went back |

FIB could add a status, so mark an order as paid only for `fib.StatusPaid`.

`PaidBy` holds the payer's name and IBAN once someone has paid. Because that's personal data, printing the payment or encoding it as JSON leaves them out. Read `PaidBy.Name` and `PaidBy.IBAN` when you need them.

## Cancel and refund

You can cancel a payment until someone pays it, and refund it afterwards:

```go
err := fib.From(r).CancelPayment(r, order.PaymentID)

err = fib.From(r).RefundPayment(r, order.PaymentID)
```

A refund always returns the full amount. No error means that FIB accepted the request, not that the money is back: the status becomes `fib.StatusRefundRequested` first, and `fib.StatusRefunded` later.

## When the result is unknown

The package sends each create, cancel and refund only once, because sending one again could do it twice. If FIB doesn't answer, or fails while it works on the call, nobody knows if it went through. The error then matches `fib.ErrResultUnknown`:

```go
err := fib.From(r).RefundPayment(r, order.PaymentID)
if errors.Is(err, fib.ErrResultUnknown) {
	// Check the payment's status before you refund it again.
}
```

After an unknown cancel or refund, check the status before you try again. After an unknown create, you can create a new payment, because the customer never saw the first one.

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

## Go live

1. Get production credentials from FIB. The ones for the stage server are separate.
2. On your server, set `FIB_CLIENT_ID` and `FIB_CLIENT_SECRET` to them, and `FIB_ENVIRONMENT` to `production`. If you set `FIB_BASE_URL` for the stage server, remove it, because it replaces the production address too.
3. Set `APP_URL` to your application's public https address. The address for FIB's callbacks starts with it.
4. Run `fib:check` on the server. It should show `Environment: production` and `Server: https://fib.prod.fib.iq`.

The package doesn't receive FIB's callbacks yet. Until it does, your application has to [check each payment](#check-a-payment) itself, for example when the customer comes back to your site.

## How calls to FIB work

- **Token.** The package gets FIB's token when it needs one, keeps it in memory, and replaces it 10 seconds before it ends. If FIB refuses a token, the package gets a new one and sends the call once more.
- **Repeats.** Status checks and requests for a token are tried up to 3 times within 30 seconds when FIB doesn't answer, or answers `429` or 5xx. Every other call is sent once.

## Errors

| Error | When | Status in a handler |
| --- | --- | --- |
| `*fib.MissingSettingsError` | A credential isn't set. `Variables` names it | 500 |
| `*fib.InvalidInputError` | The package refused a value, such as an amount of 0, and sent nothing. `Field` names it | 422 |
| `*fib.APIError` | FIB answered with a failure. It holds the `Status`, FIB's `TraceID` and the `Details` | 502 |
| `*fib.NoAnswerError` | No answer came. `Reason` says why | 503 |
| `*fib.InvalidAnswerError` | FIB reported success, but the answer can't be read | 502 |

The messages of these errors never hold your credentials, a token or the text of FIB's answer, so they're safe to log. `Details` holds FIB's own text, which could name a customer, so don't log it. Give FIB's support the `TraceID` when you ask about a request.

## Versions

| This package | Laravel Go |
| --- | --- |
| Unreleased | 0.5 |

Laravel Go is still a beta, so expect breaking changes until its first stable version.

## What FIB hasn't confirmed

FIB's public docs leave some things open. The package relies on these, and they could change:

- **The stage address.** FIB's SDK and FIB's docs give different ones, as [Settings](#settings) explains.
- **The dev address.** It's only in FIB's SDK.
- **The shape of an error.** The trace ID and the list of details come from unofficial packages. If FIB sends something else, those fields stay empty and the status is still right.
- **Limits.** FIB doesn't publish its limits for the amount, `ExpiresIn`, `RefundableFor` and `ExtraData`.
- **Refunds and categories.** FIB's own SDK has the refund call, but its public docs don't. The categories come only from unofficial packages.
- **Amounts.** FIB's docs send the amount as text and its SDK sends a number. The package sends a number, and reads both.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) has the checks to run and the rules that every change follows. The tests never contact FIB's servers.

## License

This package is open source under the [MIT license](LICENSE.md).
