# Errors and repeated calls

## Errors

| Error | When | Status in a handler |
| --- | --- | --- |
| `*fib.MissingSettingsError` | A credential isn't set. `Variables` names it | 500 |
| `*fib.InvalidInputError` | The package refused a value, such as an amount of 0 or a mistyped IBAN, and sent nothing. `Field` names it | 422 |
| `*fib.APIError` | FIB answered with a failure. It holds the `Status`, FIB's `TraceID` and the `Details` | 502 |
| `*fib.NoAnswerError` | No answer came. `Reason` says why | 503 |
| `*fib.InvalidAnswerError` | FIB reported success, but the answer can't be read | 502 |

The messages of these errors never hold your credentials, a token or the text of FIB's answer, so they're safe to log. `Details` holds FIB's own text, which could name a customer, so don't log it. Give FIB's support the `TraceID` when you ask about a request.

## How calls to FIB work

- **Token.** The package gets FIB's token when it needs one, keeps it in memory, and replaces it 10 seconds before it ends. If FIB refuses a token, the package gets a new one and sends the call once more.
- **Login.** The two login calls use their own credentials and no token. The package keeps the login's code out of debug logs and traces.
- **Repeats.** Status checks of payments and payouts, requests for a token and for a person's login details are tried up to 3 times within 30 seconds when FIB doesn't answer, or answers `429` or 5xx. Every other call is sent once.
