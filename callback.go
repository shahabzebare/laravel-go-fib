package fib

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/event"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// callbackTimeout is how long the callback route may take. The check with FIB
// can use all of callTimeout, and the listeners need time after it.
const callbackTimeout = callTimeout + 30*time.Second

// PaymentUpdated is the event that tells an application what FIB says about a
// payment. It's sent after each callback and each [Client.SyncPayment], so it
// can come more than once with the same status, and an older status can come
// after a newer one.
type PaymentUpdated struct {
	// Payment is FIB's own answer, never what a callback said.
	Payment Payment
}

// SyncPayment asks FIB for the status of a payment, sends [PaymentUpdated] with
// the answer, and returns it. Use it when a callback comes late or never. When
// a listener fails, it returns the listener's error.
func (c *Client) SyncPayment(ctx context.Context, id string) (*Payment, error) {
	payment, err := c.CheckPayment(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := event.Dispatch(ctx, PaymentUpdated{Payment: *payment}); err != nil {
		return nil, err
	}

	return payment, nil
}

// routes adds the route that receives FIB's callbacks.
func (c *Client) routes(route *routing.Router, _ *config.Config) {
	route.Post(c.connection.cfg.CallbackPath, c.receiveCallback).Name("fib.callback").Timeout(callbackTimeout)
}

// receiveCallback answers FIB's callback. Anyone can send one, so it takes only
// the payment's ID from it, and asks FIB for the rest. FIB can send the
// callback again after any answer but 202.
func (c *Client) receiveCallback(r *web.Request) *web.Response {
	callback, err := r.JSON[struct {
		ID string `json:"id"`
	}]()
	if err != nil || !isID(callback.ID) {
		return web.Abort(http.StatusBadRequest)
	}

	payment, err := c.CheckPayment(r, callback.ID)
	if err != nil {
		if isUnknownPayment(err) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(&web.Error{Status: http.StatusServiceUnavailable, Err: err})
	}

	// A listener's error can carry a status of its own, such as 404 for an
	// order that doesn't exist. That would tell FIB something else.
	if err := event.Dispatch(r, PaymentUpdated{Payment: *payment}); err != nil {
		return web.Fail(&web.Error{Status: http.StatusInternalServerError, Err: err})
	}

	return web.NoContent().WithStatus(http.StatusAccepted)
}

// isUnknownPayment reports whether FIB answered a status check with 404. A 404
// to the token request says nothing about the payment.
func isUnknownPayment(err error) bool {
	failed, ok := errors.AsType[*APIError](err)

	return ok && failed.Operation == statusCall.operation && failed.Status == http.StatusNotFound
}
