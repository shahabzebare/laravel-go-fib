package fib_test

import (
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	fib "github.com/shahabzebare/laravel-go-fib"
)

func newApp(t testing.TB, client *fib.Client, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{client},
	}, with...)
}
