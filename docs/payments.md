# Payments

How to take a payment, find out when it changes, and cancel or refund it.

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

Take the most care with [payouts](payouts.md):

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
