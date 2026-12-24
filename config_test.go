package fib_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	fib "github.com/shahabzebare/laravel-go-fib"
)

func TestTheSettingsHaveDefaults(t *testing.T) {
	t.Parallel()
	client := fib.New()
	newApp(t, client, laraveltest.Env(map[string]string{"APP_URL": "https://shop.example"}))

	want := fib.Config{
		Environment:  fib.Stage,
		CallbackPath: "/fib/callback",
		CallbackURL:  "https://shop.example/fib/callback",
	}
	if got := fib.Settings(client); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTheSettingsComeFromTheEnvironment(t *testing.T) {
	t.Parallel()
	client := fib.New()
	newApp(t, client, laraveltest.Env(map[string]string{
		"FIB_CLIENT_ID":         clientID,
		"FIB_CLIENT_SECRET":     clientSecret,
		"FIB_SSO_CLIENT_ID":     ssoClientID,
		"FIB_SSO_CLIENT_SECRET": ssoClientSecret,
		"FIB_ENVIRONMENT":       "production",
		"FIB_BASE_URL":          "https://fib.stage.fib.iq",
		"FIB_CALLBACK_PATH":     "/hooks/fib",
		"FIB_CALLBACK_URL":      "https://tunnel.example/hooks/fib",
	}))

	want := fib.Config{
		ClientID:        clientID,
		ClientSecret:    clientSecret,
		SSOClientID:     ssoClientID,
		SSOClientSecret: ssoClientSecret,
		Environment:     fib.Production,
		BaseURL:         "https://fib.stage.fib.iq",
		CallbackPath:    "/hooks/fib",
		CallbackURL:     "https://tunnel.example/hooks/fib",
	}
	if got := fib.Settings(client); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTheApplicationCanChangeTheSettingsInCode(t *testing.T) {
	t.Parallel()
	client := fib.New(func(cfg *fib.Config) {
		cfg.Environment = fib.Dev
		cfg.CallbackPath = "/hooks/fib"
	})
	newApp(t, client, credentials, laraveltest.Env(map[string]string{"APP_URL": "https://shop.example"}))

	got := fib.Settings(client)
	if got.Environment != fib.Dev || got.ClientID != clientID || got.CallbackURL != "https://shop.example/hooks/fib" {
		t.Errorf("got %v", got)
	}
}

func TestAWrongSettingStopsTheApplication(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ variable, value string }{
		{"FIB_ENVIRONMENT", "staging"},
		{"FIB_ENVIRONMENT", "Production"},
		{"FIB_BASE_URL", "http://fib-stage.fib.iq"},
		{"FIB_BASE_URL", "http://localhost.example"},
		{"FIB_BASE_URL", "fib-stage.fib.iq"},
		{"FIB_BASE_URL", "ftp://localhost"},
		{"FIB_BASE_URL", "https://"},
		{"FIB_BASE_URL", "https://user:hunter2@fib-stage.fib.iq"},
		{"FIB_BASE_URL", "https://fib-stage.fib.iq?key=hunter2"},
		{"FIB_BASE_URL", "https://fib-stage.fib.iq/{id}"},
		{"FIB_CALLBACK_PATH", "fib/callback"},
		{"FIB_CALLBACK_PATH", "//evil.example/callback"},
		{"FIB_CALLBACK_PATH", "/fib/{id}"},
		{"FIB_CALLBACK_PATH", "/fib/callback?a=b"},
		{"FIB_CALLBACK_URL", "/fib/callback"},
		{"FIB_CALLBACK_URL", "shop.example/fib/callback"},
	} {
		t.Run(test.variable+"="+test.value, func(t *testing.T) {
			t.Parallel()
			err := start(map[string]string{test.variable: test.value})

			if err == nil || !strings.Contains(err.Error(), test.variable) {
				t.Fatalf("got %v, want an error that names %s", err, test.variable)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error shows a password: %v", err)
			}
		})
	}
}

func TestEveryWrongSettingIsReportedAtOnce(t *testing.T) {
	t.Parallel()
	err := start(map[string]string{"FIB_ENVIRONMENT": "live", "FIB_BASE_URL": "nope"})

	if err == nil || !strings.Contains(err.Error(), "FIB_ENVIRONMENT") || !strings.Contains(err.Error(), "FIB_BASE_URL") {
		t.Errorf("got %v, want both variables named", err)
	}
}

func TestALocalServerMayUseHTTP(t *testing.T) {
	t.Parallel()

	for _, address := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		if err := start(map[string]string{"FIB_BASE_URL": address}); err != nil {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestPrintingTheSettingsHidesTheCredentials(t *testing.T) {
	t.Parallel()
	client := fib.New()
	newApp(t, client, credentials, laraveltest.Env(map[string]string{
		"FIB_SSO_CLIENT_ID":     ssoClientID,
		"FIB_SSO_CLIENT_SECRET": ssoClientSecret,
	}))
	settings := fib.Settings(client)

	var printed bytes.Buffer
	for _, value := range []any{settings, &settings, client, *client, []any{client, settings}} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			fmt.Fprintf(&printed, verb+"\n", value)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		printed.Write(encoded)
		slog.New(slog.NewTextHandler(&printed, nil)).Info("settings", "value", value)
		slog.New(slog.NewJSONHandler(&printed, nil)).Info("settings", "value", value)
	}

	for _, secret := range []string{clientID, clientSecret, ssoClientID, ssoClientSecret, fmt.Sprintf("%x", clientSecret), fmt.Sprintf("%x", ssoClientSecret)} {
		if strings.Contains(printed.String(), secret) {
			t.Errorf("the output shows %q:\n%s", secret, &printed)
		}
	}
}

// start starts an application with these variables and returns its error.
func start(vars map[string]string) error {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(vars),
		Packages: []laravel.Package{fib.New()},
	})

	return err
}
