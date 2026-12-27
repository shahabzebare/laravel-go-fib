# Send a payout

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

## Check a payout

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
