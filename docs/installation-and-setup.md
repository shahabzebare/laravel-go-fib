# Installation and setup

## Install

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

### Update

`go.mod` keeps the commit you installed. To move to the newest one:

```shell
go get github.com/shahabzebare/laravel-go-fib@main
go mod tidy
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
| `FIB_SSO_CLIENT_ID`, `FIB_SSO_CLIENT_SECRET` | none | Your separate credentials for [Log in with FIB](login.md), if you use it |
| `FIB_ENVIRONMENT` | `stage` | `dev`, `stage` or `production` |
| `FIB_BASE_URL` | none | Replaces the server address. It must use https, except on localhost |
| `FIB_CALLBACK_PATH` | `/fib/callback` | Where your application receives FIB's callbacks |
| `FIB_CALLBACK_URL` | `APP_URL` and the path | The full public address of that path, such as a tunnel's while you develop |

The package sends the callback address to FIB with each payment. It comes from your settings and never from a request, so a visitor can't redirect FIB's callbacks.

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

## Versions

| This package | Laravel Go |
| --- | --- |
| Unreleased | 0.5 to 0.7 |

Laravel Go is still a beta, so expect breaking changes until its first stable version.
