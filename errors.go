package fib

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"go.laravel.com/httpclient"
)

// ErrResultUnknown matches, with errors.Is, an error after which FIB may or may
// not have done what the call asked. After a cancel, a refund or authorizing a
// payout, check the status before you send it again. After creating a payment or
// starting a login, a new one is safe, because the customer never saw the first
// one. After creating a payout, see [Client.CreatePayout].
var ErrResultUnknown = errors.New("fib: the result is unknown")

// MissingSettingsError means that a call to FIB needs credentials that the
// application doesn't have.
type MissingSettingsError struct {
	// Variables names the environment variables without a value.
	Variables []string
}

func (e *MissingSettingsError) Error() string {
	return "fib: set " + strings.Join(e.Variables, " and ") + " to call FIB"
}

// InvalidInputError means that the package refused a value, and sent nothing to
// FIB.
type InvalidInputError struct {
	// Field names the value, such as "amount".
	Field string
	// Problem says what's wrong. It never quotes the value.
	Problem string
}

func (e *InvalidInputError) Error() string { return "fib: the " + e.Field + " " + e.Problem }

// StatusCode is the status that an application answers with when a handler
// fails with the error.
func (e *InvalidInputError) StatusCode() int { return http.StatusUnprocessableEntity }

// APIError means that FIB answered a call with a failure.
type APIError struct {
	// Operation is the call that failed, such as "create payment".
	Operation string
	// Status is the HTTP status of FIB's answer.
	Status int
	// TraceID is FIB's ID for the request, if it sent one. FIB's support can
	// use it to find the request.
	TraceID string
	// Details are the problems that FIB listed, if any. Their text comes from
	// FIB and could hold personal data, so Error leaves out all but the codes.
	Details []ErrorDetail

	unknown bool
}

// ErrorDetail is one problem in FIB's answer.
type ErrorDetail struct {
	Code   string
	Title  string
	Detail string
}

// plain matches the codes and trace IDs that are safe to put in a message.
var plain = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (e *APIError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "fib: FIB answered the %s request with status %d", e.Operation, e.Status)

	var notes []string
	for _, detail := range e.Details {
		if plain.MatchString(detail.Code) {
			notes = append(notes, detail.Code)
		}
	}
	if plain.MatchString(e.TraceID) {
		notes = append(notes, "trace ID "+e.TraceID)
	}
	if len(notes) > 0 {
		message.WriteString(" (" + strings.Join(notes, ", ") + ")")
	}
	if e.unknown {
		message.WriteString(", so the result is unknown")
	}

	return message.String()
}

// GoString keeps the text of Details out of %#v.
func (e *APIError) GoString() string { return e.Error() }

// StatusCode is the status that an application answers with when a handler
// fails with the error.
func (e *APIError) StatusCode() int { return http.StatusBadGateway }

// Is reports whether target is [ErrResultUnknown] and the result is unknown.
func (e *APIError) Is(target error) bool { return e.unknown && target == ErrResultUnknown }

// NoAnswerError means that no answer came from FIB.
type NoAnswerError struct {
	// Operation is the call that failed, such as "create payment".
	Operation string
	// Reason says why no answer came, such as "it timed out".
	Reason string

	unknown bool
	cause   error
}

func (e *NoAnswerError) Error() string {
	message := "fib: no answer to the " + e.Operation + " request: " + e.Reason
	if e.unknown {
		message += ", so the result is unknown"
	}

	return message
}

// StatusCode is the status that an application answers with when a handler
// fails with the error.
func (e *NoAnswerError) StatusCode() int { return http.StatusServiceUnavailable }

// Is reports whether target is [ErrResultUnknown] and the result is unknown.
func (e *NoAnswerError) Is(target error) bool { return e.unknown && target == ErrResultUnknown }

// Unwrap returns context.Canceled or context.DeadlineExceeded when one of them
// ended the call, and nil otherwise.
func (e *NoAnswerError) Unwrap() error { return e.cause }

// InvalidAnswerError means that FIB reported success with an answer that the
// package can't read.
type InvalidAnswerError struct {
	// Operation is the call that failed, such as "create payment".
	Operation string
	// Status is the HTTP status of FIB's answer.
	Status int

	unknown bool
}

func (e *InvalidAnswerError) Error() string {
	message := fmt.Sprintf("fib: FIB answered the %s request with status %d and a body that can't be read", e.Operation, e.Status)
	if e.unknown {
		message += ", so the result is unknown"
	}

	return message
}

// StatusCode is the status that an application answers with when a handler
// fails with the error.
func (e *InvalidAnswerError) StatusCode() int { return http.StatusBadGateway }

// Is reports whether target is [ErrResultUnknown] and the result is unknown.
func (e *InvalidAnswerError) Is(target error) bool { return e.unknown && target == ErrResultUnknown }

func invalidAnswer(res *httpclient.Response, call call) *InvalidAnswerError {
	return &InvalidAnswerError{Operation: call.operation, Status: res.Status, unknown: !call.repeatable}
}

// translate turns an error of the HTTP client into one of the package's own.
// The client's errors quote the start of FIB's answer, so they're never
// wrapped.
func translate(err error, call call) error {
	if failed, ok := errors.AsType[*httpclient.StatusError](err); ok {
		return apiError(failed.Response, call)
	}
	if failed, ok := errors.AsType[*httpclient.ConnectionError](err); ok {
		return noAnswer(failed, call)
	}
	// This error only happens in tests, and says which fake is missing.
	if errors.Is(err, httpclient.ErrNotFaked) {
		return err
	}

	return fmt.Errorf("fib: the %s request wasn't sent, because it's invalid or a BeforeSending hook of the application's HTTP client refused it", call.operation)
}

func apiError(res *httpclient.Response, call call) *APIError {
	// FIB's payment calls and its token call describe errors differently. A
	// body that isn't JSON leaves the fields empty.
	var body struct {
		TraceID string `json:"traceId"`
		Errors  []struct {
			Code   string `json:"code"`
			Title  string `json:"title"`
			Detail string `json:"detail"`
		} `json:"errors"`
		OAuthError       string `json:"error"`
		OAuthDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(res.Body, &body)

	failed := &APIError{
		Operation: call.operation,
		Status:    res.Status,
		TraceID:   body.TraceID,
		// A server that fails may have done the work first.
		unknown: !call.repeatable && res.ServerError(),
	}
	for _, detail := range body.Errors {
		failed.Details = append(failed.Details, ErrorDetail(detail))
	}
	if body.OAuthError != "" {
		failed.Details = append(failed.Details, ErrorDetail{Code: body.OAuthError, Detail: body.OAuthDescription})
	}

	return failed
}

func noAnswer(err *httpclient.ConnectionError, call call) *NoAnswerError {
	failed := &NoAnswerError{Operation: call.operation, unknown: !call.repeatable}

	// The error's own text can quote what the server sent, so only its kind
	// is kept.
	kind, _ := err.TraceSummary()
	switch {
	case errors.Is(err, context.Canceled):
		failed.Reason, failed.cause = "it was canceled", context.Canceled
	case kind == "timeout":
		failed.Reason, failed.cause = "it timed out", context.DeadlineExceeded
	case kind == "connection_refused":
		failed.Reason = "the server refused the connection"
	case kind == "dns":
		failed.Reason = "the server's address wasn't found"
	case kind == "tls":
		failed.Reason = "a secure connection failed"
	default:
		failed.Reason = "the connection failed"
	}

	return failed
}
