---
name: installing-laravel-go-fib
description: Installs, configures, checks or updates laravel-go-fib, the unofficial First Iraqi Bank (FIB) package, in a Laravel Go application. Use when the developer wants to add FIB or FIB payments to a Laravel Go application, when `fib:check` fails, or when laravel-go-fib needs an update.
---

# Installing laravel-go-fib

`laravel-go-fib` connects a Laravel Go application to the First Iraqi Bank (FIB) API. It's unofficial. Work through the steps in order, from the application's root directory.

## Rules

- **Never ask for the FIB credentials.** Don't ask the developer to paste a client ID or secret in the chat, and don't write one into a file, a command or a test. The developer types them into `.env`. If they paste one anyway, don't repeat it, and suggest that they ask FIB for a new secret.
- **Don't print `.env`.** Check whether a variable exists with the commands below, which never show a value.
- **Use only what the installed version has.** Its README and `docs` folder describe that. Don't guess a method, a setting or a FIB endpoint.
- **Stay on the stage server.** Set `FIB_ENVIRONMENT=production` only when the developer asks for it.

## 1. Check the application

```shell
go version
go list -m go.laravel.com
grep -n "laravel-go-fib" go.mod bootstrap/app.go
```

- Go must be 1.27 or newer.
- `go.laravel.com` must be v0.5.0 or newer. If it isn't listed, this isn't a Laravel Go application, so stop and tell the developer. The package doesn't work with Laravel for PHP.
- If `go.laravel.com` is older than v0.5.0, stop and ask the developer first. `go get` in step 2 would upgrade the framework without a question, and that can break the application. The `upgrading-laravel-go` skill does the upgrade properly.
- If the last command finds the package in both files, it's already installed. Go to step 4.

## 2. Add the package

```shell
go get github.com/shahabzebare/laravel-go-fib@main
```

Keep the `@main`. There's no release yet, and without it Go can pick an older commit. The version in `go.mod` then looks like `v0.0.0-20261224170832-ca17de6f3031`.

## 3. Register it

In `bootstrap/app.go`, import the package as `fib` and add `fib.New()` to `Packages`. Keep everything that's already there:

```go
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

If `Packages` already lists other packages, add `fib.New()` to the end of the list. Then clean up `go.mod`:

```shell
go mod tidy
```

## 4. Add the settings

Add empty entries for the credentials to `.env` and `.env.example`. This keeps values that are already there:

```shell
for file in .env .env.example; do
  [ -f "$file" ] || continue
  [ -z "$(tail -c 1 "$file")" ] || echo >> "$file"
  for name in FIB_CLIENT_ID FIB_CLIENT_SECRET; do
    grep -q "^$name=" "$file" || echo "$name=" >> "$file"
  done
done
```

Then make sure that Git ignores `.env`. This must print `.env`:

```shell
git check-ignore .env
```

Those two are the only settings that payments need. The others have defaults, and the package's `docs/installation-and-setup.md` lists them. Add one only when the developer needs it.

If the developer wants visitors to log in with FIB, add empty entries for `FIB_SSO_CLIENT_ID` and `FIB_SSO_CLIENT_SECRET` in the same way. FIB gives separate credentials for that, and the developer types them in too. `fib:check` doesn't check them.

## 5. Check the installation

Run the package's own check:

```shell
go run . fib:check
```

This is safe to run: it only asks FIB for a token, and never shows the credentials. If the developer has the `laravel` CLI, `laravel fib:check` does the same.

| Output | Meaning | What to do |
| --- | --- | --- |
| `FIB accepted the credentials.` | Everything works | Go to step 6 |
| `fib: set FIB_CLIENT_ID and FIB_CLIENT_SECRET to call FIB` | The package is installed, and the credentials that the message names are empty | This is the expected result of a new installation. Go to step 6 |
| `FIB refused the credentials.` | The credentials are wrong, or belong to another FIB server | Ask the developer to check them in `.env`, and to tell you which server FIB gave them for. Don't ask for the values |
| `no answer to the token request` | FIB can't be reached from here | Check the network. On the stage server, the developer can try FIB's other address, `FIB_BASE_URL=https://fib.stage.fib.iq` |
| `the package *fib.Client: FIB_...` | A setting has a wrong value, so the application doesn't start | Correct the setting that the message names |
| The command `fib:check` doesn't exist | The package isn't registered | Go back to step 3 |

Then run the application's own checks:

```shell
gofmt -l .
go vet ./...
go test ./...
```

## 6. Report to the developer

Tell the developer:

1. Which files you changed, and which version of the package you installed.
2. What `fib:check` said.
3. If the credentials are empty: to fill in `FIB_CLIENT_ID` and `FIB_CLIENT_SECRET` in `.env` themselves, with the credentials FIB gave them for the stage server, and then to run `fib:check` again.

Don't call the setup finished until `fib:check` says that FIB accepted the credentials.

## Using the package

Before you write code that uses the package, read the README and the page of the `docs` folder that covers your task, from the installed version. This prints its directory:

```shell
go list -m -f '{{.Dir}}' github.com/shahabzebare/laravel-go-fib
```

If they don't describe a feature, the installed version doesn't have it. Tell the developer that, and don't call FIB's API directly to fill the gap.

## Updating

```shell
go get github.com/shahabzebare/laravel-go-fib@main
go mod tidy
```

If this changes the version of `go.laravel.com` in `go.mod`, undo it and ask the developer first.

Read the package's `CHANGELOG.md` for changes that affect the application, and then repeat step 5.
