# FIB for Laravel Go

A package that connects [Laravel Go](https://laravel.com/go/docs) applications to the First Iraqi Bank (FIB) API. It's unofficial: FIB didn't make it and doesn't endorse it.

> [!WARNING]
> This package has no release yet, and it hasn't been tried with a real payment, login or payout on FIB's stage server.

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
| `FIB_SSO_CLIENT_ID`, `FIB_SSO_CLIENT_SECRET` | none | Your separate credentials for [Log in with FIB](#log-in-with-fib), if you use it |
| `FIB_ENVIRONMENT` | `stage` | `dev`, `stage` or `production` |
| `FIB_BASE_URL` | none | Replaces the server address. It must use https, except on localhost |
| `FIB_CALLBACK_PATH` | `/fib/callback` | Where your application receives FIB's callbacks |
| `FIB_CALLBACK_URL` | `APP_URL` and the path | The full public address of that path, such as a tunnel's while you develop |

The package sends the callback address to FIB with each payment. It comes from your settings and never from a request, so a visitor can't redirect FIB's callbacks.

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

## Handle `PaymentUpdated`

FIB calls your application when a payment changes. The package adds the route for that, `POST /fib/callback`, with the name `fib.callback`. FIB doesn't sign its callbacks, so anyone could send a fake one. That's why the package takes only the payment's ID from a callback, asks FIB for the status, and then sends the `fib.PaymentUpdated` event with FIB's answer.

Listen for the event to mark the order as paid:

```go
// listeners/mark_order_paid.go
package listeners

import (
	"context"
	"fmt"

	fib "github.com/shahabzebare/laravel-go-fib"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func MarkOrderPaid(ctx context.Context, e fib.PaymentUpdated) error {
	if e.Payment.Status != fib.StatusPaid {
		return nil
	}

	order, err := model.Query[models.Order]().WhereEq("payment_id", e.Payment.ID).First(ctx)
	if err != nil {
		return err
	}
	if e.Payment.Amount != order.Total {
		return fmt.Errorf("order %d costs %d IQD, but its payment is for %d IQD", order.ID, order.Total, e.Payment.Amount)
	}

	// Only one event can change the order from pending to paid.
	changed, err := model.Query[models.Order]().
		WhereEq("id", order.ID).
		WhereEq("status", "pending").
		Update(ctx, db.Values{"status": "paid"})
	if err != nil || changed == 0 {
		return err
	}

	// Send the receipt, prepare the delivery, and so on.

	return nil
}
```

```go
// listeners/listeners.go
var All = []laravel.Listener{
	laravel.Listen(MarkOrderPaid),
}
```

> [!IMPORTANT]
> The event can come more than once for the same payment, also with the same status, and two can come at the same time. In your listener, find the order by the payment ID you saved, check the amount, and do nothing if the order already has that status. An older status can arrive after a newer one, so don't move a paid order back to pending when an event says `fib.StatusUnpaid`.

`e.Payment` holds the same fields as the answer of `CheckPayment`, described in the next section.

The route answers FIB with one of these:

| Status | When |
| --- | --- |
| `202` | FIB confirmed the status, and every listener succeeded |
| `400` | The body isn't JSON or has no valid payment ID |
| `404` | FIB doesn't know the payment |
| `503` | The check with FIB failed in any other way |
| `500` | A listener returned an error, whatever status that error has |

FIB can send the callback again after any answer but `202`. Laravel reports the error behind a `503` or a `500`, so you find it in your log. Move slow work, such as sending an email, to a [queued listener](https://laravel.com/go/docs/events#queued-listeners), so FIB gets its answer quickly.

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

The package sends each create, cancel, refund and authorize call only once, because sending one again could do it twice. If FIB doesn't answer, or fails while it works on the call, nobody knows if it went through. The error then matches `fib.ErrResultUnknown`:

```go
err := fib.From(r).RefundPayment(r, order.PaymentID)
if errors.Is(err, fib.ErrResultUnknown) {
	// Check the payment's status before you refund it again.
}
```

After an unknown cancel or refund, check the status before you try again. After an unknown create, you can create a new payment, because the customer never saw the first one.

Take the most care with [payouts](#send-a-payout):

- **After an unknown authorize,** the money may be on its way. Ask `CheckPayout` for the status, and don't authorize again if it's `fib.PayoutAuthorized`. If it's still `fib.PayoutCreated`, FIB may not be done yet, so wait and check again before you decide.
- **After an unknown create,** FIB may hold a payout whose ID you never got. As far as known, it sends no money, because nobody authorizes it. You can create a new one, and authorize only the ID you saved.

## When a callback doesn't come

A callback can come late or never. `SyncPayment` asks FIB for the status and sends the same `PaymentUpdated` event as a callback, so your listener does the rest:

```go
payment, err := fib.From(r).SyncPayment(r, order.PaymentID)
```

It returns the payment too, or the error of the check or of the listener that failed. Call it from the page where the customer waits, or from a [scheduled task](https://laravel.com/go/docs/scheduling) that goes through the unpaid orders:

```go
func SyncPendingOrders(ctx context.Context) error {
	orders, err := model.Query[models.Order]().WhereEq("status", "pending").Get(ctx)
	if err != nil {
		return err
	}
	for _, order := range orders {
		if _, err := fib.From(ctx).SyncPayment(ctx, order.PaymentID); err != nil {
			laravel.Report(ctx, err)
		}
	}

	return nil
}
```

Stop asking once the payment is paid or declined. If you only want to know the status, without an event, use `CheckPayment`.

Inside a database transaction, Laravel runs the listeners after the commit. `SyncPayment` then can't return a listener's error, so call it outside one.

## Log in with FIB

Your visitors can log in with their FIB app instead of a password. You show a QR code or a link, they confirm in the app, and you get their details from FIB.

FIB gives you separate credentials for this. Put them in `.env`:

```ini
FIB_SSO_CLIENT_ID=your-login-client-id
FIB_SSO_CLIENT_SECRET=your-login-client-secret
```

`StartLogin` starts a login and returns what to show. `CheckLogin` returns the person who confirmed it:

```go
// handlers/fiblogin/handlers.go
package fiblogin

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"net/http"

	fib "github.com/shahabzebare/laravel-go-fib"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

func Store(r *web.Request) *web.Response {
	login, err := fib.From(r).StartLogin(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("fib-login", map[string]any{
		"QRCode":  template.URL(login.QRCode),
		"AppLink": login.PersonalAppLink,
	})
}

func Check(r *web.Request) *web.Response {
	person, err := fib.From(r).CheckLogin(r)
	if errors.Is(err, fib.ErrLoginNotConfirmed) {
		return web.NoContent().WithStatus(http.StatusAccepted)
	}
	if errors.Is(err, fib.ErrNoLogin) {
		return web.NoContent().WithStatus(http.StatusGone)
	}
	if err != nil {
		return web.Fail(err)
	}

	user, err := findOrCreateUser(r, person)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func findOrCreateUser(ctx context.Context, person *fib.Person) (*models.User, error) {
	user, err := model.Query[models.User]().WhereEq("iban", person.IBAN).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		user = models.User{Name: person.Name, IBAN: person.IBAN}
		err = model.Create(ctx, &user)
	}

	return &user, err
}
```

```go
// routes/web.go
route.Post("/login/fib", fiblogin.Store)
route.Get("/login/fib/check", fiblogin.Check)
```

The page asks your application every few seconds if the visitor has confirmed:

```html
<!-- resources/views/fib-login.html -->

<img src="{{.QRCode}}" alt="Scan this code with the FIB app">
<a href="{{.AppLink}}">Open the FIB app</a>

<script nonce="{{cspNonce}}">
async function check() {
	const status = await fetch('/login/fib/check').then((response) => response.status, () => 0)

	if (status === 204) {
		location = '/dashboard'
	} else if (status === 410) {
		location = '/login'
	} else {
		setTimeout(check, 3000)
	}
}

setTimeout(check, 3000)
</script>
```

| Answer of `CheckLogin` | Meaning |
| --- | --- |
| A `*fib.Person` | The person confirmed. You get the details once, and the login then leaves the session |
| `fib.ErrLoginNotConfirmed` | Not confirmed yet, so ask again in a few seconds |
| `fib.ErrNoLogin` | Nothing to wait for: the visitor's session has no login, it already gave its details, or it expired. Start a new one |
| Another error | The call failed, as described in [Errors](#errors) |

Whoever has a login's code can get the person's details from FIB. That's why the package keeps the code in the visitor's session, never returns it, and never reads it from a request. Both methods take the `*web.Request` and need a route with a session, as every route in `routes/web.go` has. Choose a [session driver](https://laravel.com/go/docs/session#configuration) that stores sessions on your server, such as `database`, and not `cookie`. A session holds one login at a time, so a new one replaces the one before it.

`fib.Person` has the `Name`, `IBAN`, `DateOfBirth`, `PhoneNumber` and `Gender`. All of them are text, as FIB sent it, and any of them but the `IBAN` can be empty. FIB sends no ID for a customer, so the example finds the user by IBAN. Its `users` table needs an `iban` column with a unique index, and must allow a user without an email address or a password. Because all of this is personal data, printing the person or encoding it as JSON shows none of it.

The call that starts a login is sent only once. After an error that matches `fib.ErrResultUnknown`, starting a new one is safe. `fib:check` doesn't try these credentials, because the only way to do that is to start a real login.

> [!NOTE]
> This is the login in FIB's own Node SDK. FIB's website describes a different one, based on OpenID Connect, which this package doesn't support.

## Send a payout

> [!WARNING]
> Payouts are experimental. FIB has no public docs for them, and its own SDK doesn't have them. The calls come from unofficial packages and haven't been tried with FIB, so they can change or fail. Ask FIB if your business has access to payouts, and test them on the stage server before you send real money.

A payout sends money from your FIB account to an IBAN. It takes two steps: `CreatePayout` prepares it, and `AuthorizePayout` sends the money. They use the same credentials as payments. Save the payout's ID between the two:

```go
package payouts

import (
	"net/http"

	fib "github.com/shahabzebare/laravel-go-fib"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	payout, err := fib.From(r).CreatePayout(r, fib.NewPayout{
		Amount:      numeric.FromInt(5000),
		Currency:    fib.CurrencyIQD,
		IBAN:        "IQ23FIQB004073628710001",
		Description: "Refund for order 1042",
	})
	if err != nil {
		return web.Fail(err)
	}

	err = db.Table("payouts").Insert(r, db.Values{"payout_id": payout.ID, "status": "created"})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func Authorize(r *web.Request) *web.Response {
	id := r.PathValue("payout")

	// Only one request can change the payout from created to authorizing.
	changed, err := db.Table("payouts").
		WhereEq("payout_id", id).
		WhereEq("status", "created").
		Update(r, db.Values{"status": "authorizing"})
	if err != nil {
		return web.Fail(err)
	}
	if changed == 0 {
		return web.NoContent().WithStatus(http.StatusConflict)
	}

	if err := fib.From(r).AuthorizePayout(r, id); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
```

Let only people you trust reach these routes, for example with [authorization](https://laravel.com/go/docs/authorization).

> [!IMPORTANT]
> `AuthorizePayout` moves real money, and FIB has no known call to undo it. Nobody knows what FIB does with a second authorization of the same payout, so make sure that your application sends only one, as the example does.

These are the fields of `fib.NewPayout`. All but `Description` are required:

| Field | Meaning |
| --- | --- |
| `Amount` | A [`numeric.Decimal`](https://laravel.com/go/docs/database#dates-times-and-decimals) above zero. Create it from an integer or from text, never from a float |
| `Currency` | `fib.CurrencyIQD`, `fib.CurrencyUSD` or `fib.CurrencyEUR`. There's no default |
| `IBAN` | The account that receives the money. The package checks its form and its check digits, so a typing mistake is an error before anything is sent. It can't know whose account it is |
| `Description` | What the payout is for |

### Check a payout

FIB isn't known to send callbacks for payouts, so ask for the status:

```go
payout, err := fib.From(r).CheckPayout(r, id)
if err != nil {
	return web.Fail(err)
}

if payout.Status == fib.PayoutAuthorized {
	// FIB accepted the authorization.
}
```

| Status | Meaning |
| --- | --- |
| `fib.PayoutCreated` | Nobody has authorized the payout, or FIB hasn't handled the authorization yet |
| `fib.PayoutAuthorized` | The payout is authorized. `AuthorizedAt` says when |
| `fib.PayoutFailed` | The payout failed. `FailedAt` says when, and `FailureReason` can say why |

FIB could send another status, so never take one that isn't in this table for a payout that succeeded.

`Amount` is a `*numeric.Decimal`. It's nil when FIB's answer has no amount that can be read, so check that before you use it. Compare amounts with `Equal`, not with `==`. Printing a payout or encoding it as JSON leaves out the `IBAN` and the `FailureReason`, because they can hold personal data.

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

## Go live

1. Ask FIB for production credentials. The ones for the stage server are separate. Put them in `FIB_CLIENT_ID` and `FIB_CLIENT_SECRET`, and the ones for the login in `FIB_SSO_CLIENT_ID` and `FIB_SSO_CLIENT_SECRET`.
2. Set `FIB_ENVIRONMENT=production`, and remove `FIB_BASE_URL` and `FIB_CALLBACK_URL` if you set them while developing.
3. Set `APP_URL` to your public address, with https.
4. If you send payouts, ask FIB if your production credentials allow them.
5. Run `fib:check` on the server. It should show `Environment: production` and `Server: https://fib.prod.fib.iq`.

## How calls to FIB work

- **Token.** The package gets FIB's token when it needs one, keeps it in memory, and replaces it 10 seconds before it ends. If FIB refuses a token, the package gets a new one and sends the call once more.
- **Login.** The two login calls use their own credentials and no token. The package keeps the login's code out of debug logs and traces.
- **Repeats.** Status checks of payments and payouts, requests for a token and for a person's login details are tried up to 3 times within 30 seconds when FIB doesn't answer, or answers `429` or 5xx. Every other call is sent once.

## Errors

| Error | When | Status in a handler |
| --- | --- | --- |
| `*fib.MissingSettingsError` | A credential isn't set. `Variables` names it | 500 |
| `*fib.InvalidInputError` | The package refused a value, such as an amount of 0 or a mistyped IBAN, and sent nothing. `Field` names it | 422 |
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
- **Callbacks.** FIB's docs don't say which answer it expects or how often it tries again. Unofficial packages say that it expects `202` and tries up to 5 times.
- **Login.** The calls come from FIB's Node SDK. Its public docs don't have them.
- **A login that isn't confirmed.** FIB doesn't say what it answers while the visitor hasn't confirmed, refuses or runs out of time. The package follows an unofficial one and takes `404`, `202` and an empty answer as "not confirmed yet", and also an answer without any details. A refused login therefore looks like one that still waits, until its time is over. If FIB sends no end time that can be read, `CheckLogin` never says that the login expired.
- **The person's details.** FIB doesn't say how it writes the date of birth, the phone number or the gender, or whether a customer's IBAN can change. An answer with details but no IBAN is an `*fib.InvalidAnswerError`, because it could match the wrong user.
- **`RedirectionURL`.** `StartLogin` returns it when FIB sends it, but FIB doesn't say what it's for.
- **Payouts.** Everything about them comes from three unofficial packages that agree on the calls: the addresses, the fields, the statuses and the currencies. FIB hasn't said how a business gets access.
- **A payout's amount.** The package sends it as a number, such as `5000` or `12.5`, as the unofficial packages do. FIB could want text instead. It reads both.
- **A payout's dates.** One unofficial package shows them as text and another as Unix seconds, so the package reads both, to the second.
- **What `AUTHORIZED` means.** FIB doesn't say if the money has arrived by then, if an authorized payout can still fail, or what happens to a payout that's authorized twice or never.
- **A payout's limits.** FIB doesn't publish any for the amount or the description, so the package passes on what FIB refuses.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) has the checks to run and the rules that every change follows. The tests never contact FIB's servers.

## License

This package is open source under the [MIT license](LICENSE.md).
