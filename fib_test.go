package fib_test

import (
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	fib "github.com/shahabzebare/laravel-go-fib"
)

func TestAnApplicationLoadsThePackage(t *testing.T) {
	client := fib.New()
	app := newApp(t, client)

	if got := fib.From(app.Context()); got != client {
		t.Errorf("From returned %p, want the installed client %p", got, client)
	}
}

func TestAHandlerReachesThePackage(t *testing.T) {
	client := fib.New()
	app := newApp(t, client, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Routes.Web = func(route *routing.Router, _ *config.Config) {
			route.Get("/host", func(r *web.Request) *web.Response {
				if fib.From(r) != client {
					return web.Abort(500)
				}

				return web.Text("ok")
			})
		}
	}))

	app.Get("/host").AssertOK().AssertSee("ok")
}

func TestThePackageCanBeRegisteredMoreThanOnce(t *testing.T) {
	client := fib.New()

	for range 2 {
		app := newApp(t, client)

		if got := fib.From(app.Context()); got != client {
			t.Errorf("From returned %p, want the installed client %p", got, client)
		}
	}
}

func TestFromPanicsWhenThePackageIsNotInstalled(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{})

	defer func() {
		if recover() == nil {
			t.Error("From didn't panic without the package")
		}
	}()

	fib.From(app.Context())
}
