# FIB for Laravel Go

A package that connects [Laravel Go](https://laravel.com/go/docs) applications to the First Iraqi Bank (FIB) API. It's unofficial: FIB didn't make it and doesn't endorse it.

> [!WARNING]
> This package is under construction. It connects to FIB and checks your credentials, but it can't take payments yet, and there's no release.

## Planned

| Version | What it adds |
| --- | --- |
| 0.1 | Create, check, cancel and refund payments, and receive FIB's callbacks |
| 0.2 | Login with FIB |
| 0.3 | Payouts, marked experimental |

## Install

You need Go 1.27 or newer and a Laravel Go application. Add the module:

```shell
go get github.com/shahabzebare/laravel-go-fib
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

The two callback settings are read and checked, but nothing uses them until the package can take payments.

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

## How calls to FIB work

- **Token.** The package gets FIB's token when it needs one, keeps it in memory, and replaces it 10 seconds before it ends. If FIB refuses a token, the package gets a new one and sends the call once more.
- **Repeats.** Requests for a token are tried up to 3 times when FIB doesn't answer, or answers `429` or 5xx.

## Errors

| Error | When | Status in a handler |
| --- | --- | --- |
| `*fib.MissingSettingsError` | A credential isn't set. `Variables` names it | 500 |
| `*fib.APIError` | FIB answered with a failure. It holds the `Status`, FIB's `TraceID` and the `Details` | 502 |
| `*fib.NoAnswerError` | No answer came. `Reason` says why | 503 |
| `*fib.InvalidAnswerError` | FIB reported success, but the answer can't be read | 502 |

The messages of these errors never hold your credentials, a token or the text of FIB's answer, so they're safe to log. `Details` holds FIB's own text, which could name a customer, so don't log it. Give FIB's support the `TraceID` when you ask about a request.

## Versions

| This package | Laravel Go |
| --- | --- |
| Unreleased | 0.5 |

Laravel Go is still a beta, so expect breaking changes until its first stable version.

## Develop

```shell
gofmt -l .
go vet ./...
go test -race ./...
```

The tests never contact FIB's servers.

## License

This package is open source under the [MIT license](LICENSE.md).
