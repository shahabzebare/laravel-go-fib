# Changelog

This file lists every notable change to this package. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added for 0.3

- Payouts, marked experimental because FIB hasn't confirmed the calls: `CreatePayout`, `AuthorizePayout` and `CheckPayout`. Amounts are a `numeric.Decimal`, the IBAN is checked before anything is sent, and creating and authorizing are sent only once.

### Added for 0.2

- Login with FIB: `StartLogin` and `CheckLogin`, with their own `FIB_SSO_CLIENT_ID` and `FIB_SSO_CLIENT_SECRET`. The login's code stays in the visitor's session, and printing or encoding a `Person` hides the details.

### Added for 0.1

- A package that a Laravel Go application can install with `fib.New()` and reach with `fib.From`.
- Settings from the environment or from functions passed to `fib.New`, checked when the application starts.
- FIB's token, kept in memory, shared between calls and renewed before it ends.
- The package's own errors, which keep credentials and personal data out of logs.
- The `fib:check` command, which shows the FIB server and checks the credentials.
- Payments: `CreatePayment`, `CheckPayment`, `CancelPayment` and `RefundPayment`. Only status checks are repeated, and `ErrResultUnknown` says when FIB may have acted on a call that failed.
- The `fib.callback` route, which receives FIB's callbacks and checks each one with FIB, and `SyncPayment` for when a callback doesn't come. Both send the `PaymentUpdated` event with FIB's own answer.
- Laravel Go 0.6 and 0.7 are tested as well as 0.5.
- Guides in the `docs` folder, a shorter README, and a security policy.
- The `installing-laravel-go-fib` skill, which a coding agent follows to install the package in an application.
