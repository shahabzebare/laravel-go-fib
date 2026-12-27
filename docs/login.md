# Log in with FIB

Your visitors can log in with their FIB app instead of a password. You show a QR code or a link, they confirm in the app, and you get their details from FIB.

FIB gives you separate credentials for this. Put them in `.env`:

```ini
FIB_SSO_CLIENT_ID=your-login-client-id
FIB_SSO_CLIENT_SECRET=your-login-client-secret
```

`StartLogin` starts a login and returns what to show. `CheckLogin` returns the person who confirmed it:

```go
// handlers/fiblogin/handlers.go
package fiblogin

import (
	"context"
	"database/sql"
	"errors"
	"html/template"
	"net/http"

	fib "github.com/shahabzebare/laravel-go-fib"
	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

func Store(r *web.Request) *web.Response {
	login, err := fib.From(r).StartLogin(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("fib-login", map[string]any{
		"QRCode":  template.URL(login.QRCode),
		"AppLink": login.PersonalAppLink,
	})
}

func Check(r *web.Request) *web.Response {
	person, err := fib.From(r).CheckLogin(r)
	if errors.Is(err, fib.ErrLoginNotConfirmed) {
		return web.NoContent().WithStatus(http.StatusAccepted)
	}
	if errors.Is(err, fib.ErrNoLogin) {
		return web.NoContent().WithStatus(http.StatusGone)
	}
	if err != nil {
		return web.Fail(err)
	}

	user, err := findOrCreateUser(r, person)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func findOrCreateUser(ctx context.Context, person *fib.Person) (*models.User, error) {
	user, err := model.Query[models.User]().WhereEq("iban", person.IBAN).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		user = models.User{Name: person.Name, IBAN: person.IBAN}
		err = model.Create(ctx, &user)
	}

	return &user, err
}
```

```go
// routes/web.go
route.Post("/login/fib", fiblogin.Store)
route.Get("/login/fib/check", fiblogin.Check)
```

The page asks your application every few seconds if the visitor has confirmed:

```html
<!-- resources/views/fib-login.html -->

<img src="{{.QRCode}}" alt="Scan this code with the FIB app">
<a href="{{.AppLink}}">Open the FIB app</a>

<script nonce="{{cspNonce}}">
async function check() {
	const status = await fetch('/login/fib/check').then((response) => response.status, () => 0)

	if (status === 204) {
		location = '/dashboard'
	} else if (status === 410) {
		location = '/login'
	} else {
		setTimeout(check, 3000)
	}
}

setTimeout(check, 3000)
</script>
```

| Answer of `CheckLogin` | Meaning |
| --- | --- |
| A `*fib.Person` | The person confirmed. You get the details once, and the login then leaves the session |
| `fib.ErrLoginNotConfirmed` | Not confirmed yet, so ask again in a few seconds |
| `fib.ErrNoLogin` | Nothing to wait for: the visitor's session has no login, it already gave its details, or it expired. Start a new one |
| Another error | The call failed, as described in [Errors](errors.md#errors) |

Whoever has a login's code can get the person's details from FIB. That's why the package keeps the code in the visitor's session, never returns it, and never reads it from a request. Both methods take the `*web.Request` and need a route with a session, as every route in `routes/web.go` has. Choose a [session driver](https://laravel.com/go/docs/session#configuration) that stores sessions on your server, such as `database`, and not `cookie`. A session holds one login at a time, so a new one replaces the one before it.

`fib.Person` has the `Name`, `IBAN`, `DateOfBirth`, `PhoneNumber` and `Gender`. All of them are text, as FIB sent it, and any of them but the `IBAN` can be empty. FIB sends no ID for a customer, so the example finds the user by IBAN. Its `users` table needs an `iban` column with a unique index, and must allow a user without an email address or a password. Because all of this is personal data, printing the person or encoding it as JSON shows none of it.

The call that starts a login is sent only once. After an error that matches `fib.ErrResultUnknown`, starting a new one is safe. `fib:check` doesn't try these credentials, because the only way to do that is to start a real login.

> [!NOTE]
> This is the login in FIB's own Node SDK. FIB's website describes a different one, based on OpenID Connect, which this package doesn't support.
