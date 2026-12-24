# Changelog

This file lists every notable change to this package. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- A package that a Laravel Go application can install with `fib.New()` and reach with `fib.From`.
- Settings from the environment or from functions passed to `fib.New`, checked when the application starts.
- FIB's token, kept in memory, shared between calls and renewed before it ends.
- The package's own errors, which keep credentials and personal data out of logs.
- The `fib:check` command, which shows the FIB server and checks the credentials.
- Payments: `CreatePayment`, `CheckPayment`, `CancelPayment` and `RefundPayment`. Only status checks are repeated, and `ErrResultUnknown` says when FIB may have acted on a call that failed.
- The `fib.callback` route, which receives FIB's callbacks and checks each one with FIB, and `SyncPayment` for when a callback doesn't come. Both send the `PaymentUpdated` event with FIB's own answer.
- The `installing-laravel-go-fib` skill, which a coding agent follows to install the package in an application.
