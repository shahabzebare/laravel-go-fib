# Contributing

You need Go 1.27 or newer. Run these before you open a pull request. GitHub runs the same ones:

```shell
gofmt -l .
go vet ./...
go test -race ./...
```

## Rules for every change

- **Read the framework's docs first.** They come with the installed version of Laravel Go, in the directory that `go list -m -f '{{.Dir}}/docs' go.laravel.com` prints.
- **Never invent a FIB endpoint or field.** Use what FIB's docs or FIB's own SDKs show. If only an unofficial package shows it, say so in the README under "What FIB hasn't confirmed".
- **Tests use fake answers**, never FIB's servers, and never real credentials.
- **Send a create, cancel, refund or authorize call only once.** When no answer comes, the error says that the result is unknown. The one exception is a `401`: FIB refused the token, so the call goes out once more with a new one.
- **Never trust a callback.** Ask FIB for the status.
- **No floating-point numbers for money.**
- **Keep the credentials, tokens and customer data out of errors, logs and debug output.**

## Documentation

A change to what developers can do isn't complete without its documentation:

| File | What belongs there |
| --- | --- |
| `README.md` | How to use everything that works now, and nothing that doesn't |
| `CHANGELOG.md` | One line under `Unreleased` for each change a developer notices |
| `.agents/skills/installing-laravel-go-fib/SKILL.md` | How a coding agent installs, checks and updates the package. It sends the agent to the README for everything else, so change it only when a step, a needed setting or a `fib:check` message changes |

The README's sections come in this order. Add the ones that are missing when their feature works:

1. What the package is, and what's planned
2. Install
3. Settings
4. Check your credentials
5. Take a payment
6. Handle `PaymentUpdated`
7. Check a payment
8. Cancel and refund
9. When the result is unknown
10. When a callback doesn't come
11. Log in with FIB
12. Test your application
13. Develop with a tunnel
14. Go live
15. How calls to FIB work
16. Errors
17. Versions
18. What FIB hasn't confirmed
19. Contributing and license

Run every command and example before you add it.

The first release changes the `@main` in the install and update commands of the README and the skill, and the warning at the top of the README.
