# FIB for Laravel Go

A package that connects [Laravel Go](https://laravel.com/go/docs) applications to the First Iraqi Bank (FIB) API. It's unofficial: FIB didn't make it and doesn't endorse it.

> [!WARNING]
> This package is under construction. An application can install it, but it can't take payments yet, and there's no release.

## Planned

| Version | What it adds |
| --- | --- |
| 0.1 | Create, check, cancel and refund payments, receive FIB's callbacks, and check your credentials with `fib:check` |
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
