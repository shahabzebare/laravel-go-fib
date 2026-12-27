# FIB for Laravel Go

[![Tests](https://img.shields.io/github/actions/workflow/status/shahabzebare/laravel-go-fib/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/shahabzebare/laravel-go-fib/actions/workflows/tests.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/shahabzebare/laravel-go-fib.svg)](https://pkg.go.dev/github.com/shahabzebare/laravel-go-fib)

A package that connects [Laravel Go](https://laravel.com/go/docs) applications to the First Iraqi Bank (FIB) API. It's unofficial: FIB didn't make it and doesn't endorse it.

> [!WARNING]
> This package has no release yet, and it hasn't been tried with a real payment, login or payout on FIB's stage server.

Create a payment and show the customer how to pay:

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

When FIB says that the payment changed, the package asks FIB for the status itself and sends your application the `fib.PaymentUpdated` event. It can also cancel and refund payments, let visitors log in with FIB, and send payouts.

## Installation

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

Put the credentials you got from FIB in `.env`:

```ini
FIB_CLIENT_ID=your-client-id
FIB_CLIENT_SECRET=your-client-secret
```

Then check them:

```shell
laravel fib:check
```

[Installation and setup](docs/installation-and-setup.md) lists every setting, and shows how to update the package.

### With a coding agent

The package comes with an [Agent Skill](https://agentskills.io) that installs it, adds the settings and checks the result. Paste this prompt into your coding agent, in your application's directory:

```text
Download https://raw.githubusercontent.com/shahabzebare/laravel-go-fib/main/.agents/skills/installing-laravel-go-fib/SKILL.md into .agents/skills/installing-laravel-go-fib/SKILL.md, list `installing-laravel-go-fib` under the Skills section of AGENTS.md if it isn't already there, and then follow that skill to install laravel-go-fib in this application.
```

The agent leaves the credentials empty. Fill them in yourself in `.env`, and never paste them into a chat.

## Documentation

- [Installation and setup](docs/installation-and-setup.md): the settings, `fib:check`, updates and the supported versions
- [Payments](docs/payments.md): take, check, cancel and refund a payment, and handle `fib.PaymentUpdated`
- [Log in with FIB](docs/login.md)
- [Send a payout](docs/payouts.md) (experimental)
- [Testing](docs/testing.md): fake FIB in your tests, and receive callbacks on your own computer
- [Errors and repeated calls](docs/errors.md)
- [Go live](docs/going-live.md)
- [What FIB hasn't confirmed](docs/unconfirmed.md)

## Testing

```shell
go test -race ./...
```

The tests never contact FIB's servers.

## Changelog

[CHANGELOG.md](CHANGELOG.md) lists what changed in each version.

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) has the checks to run and the rules that every change follows.

## Security vulnerabilities

[SECURITY.md](SECURITY.md) says how to report one.

## Credits

- [Shahab Zebari](https://github.com/shahabzebare)
- [All contributors](https://github.com/shahabzebare/laravel-go-fib/graphs/contributors)

## License

This package is open source under the [MIT license](LICENSE.md).
