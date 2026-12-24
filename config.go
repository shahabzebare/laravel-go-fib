package fib

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	laravel "go.laravel.com"
)

// Environment names one of FIB's servers.
type Environment string

// FIB's environments.
const (
	Dev        Environment = "dev"
	Stage      Environment = "stage"
	Production Environment = "production"
)

// servers holds the address of each environment, from FIB's own SDK.
var servers = map[Environment]string{
	Dev:        "https://fib-dev.fib.iq",
	Stage:      "https://fib-stage.fib.iq",
	Production: "https://fib.prod.fib.iq",
}

// Config is the package's settings. Printing it never shows the client IDs or
// the secrets.
type Config struct {
	// ClientID and ClientSecret are the payment credentials from FIB.
	// FIB_CLIENT_ID and FIB_CLIENT_SECRET set them. An application starts
	// without them, and its first call to FIB returns a
	// [*MissingSettingsError].
	ClientID     string `json:"-"`
	ClientSecret string `json:"-"`
	// SSOClientID and SSOClientSecret are the separate credentials for Login
	// with FIB. FIB_SSO_CLIENT_ID and FIB_SSO_CLIENT_SECRET set them, and only
	// [Client.StartLogin] and [Client.CheckLogin] need them.
	SSOClientID     string `json:"-"`
	SSOClientSecret string `json:"-"`
	// Environment chooses FIB's server. FIB_ENVIRONMENT sets it, and it is
	// [Stage] unless set.
	Environment Environment
	// BaseURL replaces the address of the environment's server.
	// FIB_BASE_URL sets it. It must use https, except on localhost.
	BaseURL string
	// CallbackPath is where the application receives FIB's callbacks.
	// FIB_CALLBACK_PATH sets it, and it is /fib/callback unless set.
	CallbackPath string
	// CallbackURL is the full public address of the callback path.
	// FIB_CALLBACK_URL sets it, and it is APP_URL followed by CallbackPath
	// unless set.
	CallbackURL string
}

// Format hides the credentials from every fmt verb.
func (c Config) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "fib.Config{Environment:%q BaseURL:%q CallbackPath:%q CallbackURL:%q ClientID:%s ClientSecret:%s SSOClientID:%s SSOClientSecret:%s}",
		string(c.Environment), c.BaseURL, c.CallbackPath, c.CallbackURL, presence(c.ClientID), presence(c.ClientSecret), presence(c.SSOClientID), presence(c.SSOClientSecret))
}

func presence(value string) string {
	if value == "" {
		return "[not set]"
	}

	return "[hidden]"
}

// readConfig reads the settings from the environment, applies the
// application's changes, and checks the result.
func readConfig(app *laravel.Registrar, configure []func(cfg *Config)) (Config, error) {
	env := app.Env()
	cfg := Config{
		ClientID:        env.String("FIB_CLIENT_ID"),
		ClientSecret:    env.String("FIB_CLIENT_SECRET"),
		SSOClientID:     env.String("FIB_SSO_CLIENT_ID"),
		SSOClientSecret: env.String("FIB_SSO_CLIENT_SECRET"),
		Environment:     Environment(env.String("FIB_ENVIRONMENT", string(Stage))),
		BaseURL:         env.String("FIB_BASE_URL"),
		CallbackPath:    env.String("FIB_CALLBACK_PATH", "/fib/callback"),
		CallbackURL:     env.String("FIB_CALLBACK_URL"),
	}
	for _, change := range configure {
		change(&cfg)
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}

	// The address comes from the settings, never from a request, so a
	// visitor's Host header can't redirect FIB's callbacks.
	if cfg.CallbackURL == "" {
		cfg.CallbackURL = strings.TrimRight(app.Config().App.URL, "/") + cfg.CallbackPath
	}

	return cfg, nil
}

// validate reports every setting with a wrong value. Missing credentials
// aren't an error here, because developers run commands before they have any.
func (c Config) validate() error {
	var problems []error
	if _, ok := servers[c.Environment]; !ok {
		problems = append(problems, fmt.Errorf("FIB_ENVIRONMENT is %q: use dev, stage or production", string(c.Environment)))
	}
	if c.BaseURL != "" {
		if err := checkBaseURL(c.BaseURL); err != nil {
			problems = append(problems, fmt.Errorf("FIB_BASE_URL %w", err))
		}
	}
	if !isPath(c.CallbackPath) {
		problems = append(problems, fmt.Errorf("FIB_CALLBACK_PATH is %q: use a plain path that starts with a slash, such as /fib/callback", c.CallbackPath))
	}
	if c.CallbackURL != "" {
		if u, err := url.Parse(c.CallbackURL); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Hostname() == "" {
			problems = append(problems, errors.New("FIB_CALLBACK_URL must be a full address, such as https://shop.example/fib/callback"))
		}
	}

	return errors.Join(problems...)
}

// checkBaseURL returns what's wrong with a server address. It never quotes the
// address, which could hold a password.
func checkBaseURL(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.Opaque != "" {
		return errors.New("must be a full address, such as https://fib-stage.fib.iq")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(address, "{}") {
		return errors.New("must hold only a server address, without a user, a query string, a fragment or braces")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLocal(u.Hostname())) {
		return errors.New("must use https, except on localhost")
	}

	return nil
}

func isLocal(host string) bool {
	ip := net.ParseIP(host)

	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// isPath reports whether path is a literal path, without a host, a query
// string, or the braces of a route parameter.
func isPath(path string) bool {
	u, err := url.Parse(path)

	return err == nil && strings.HasPrefix(path, "/") && u.Path == path && !strings.ContainsAny(path, "{} ")
}

// server returns the address that calls go to.
func (c Config) server() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}

	return servers[c.Environment]
}

// missing returns an error that names the payment credentials without a value,
// or nil.
func (c Config) missing() error {
	return missing("FIB_CLIENT_ID", c.ClientID, "FIB_CLIENT_SECRET", c.ClientSecret)
}

// missingSSO does the same for the credentials of Login with FIB.
func (c Config) missingSSO() error {
	return missing("FIB_SSO_CLIENT_ID", c.SSOClientID, "FIB_SSO_CLIENT_SECRET", c.SSOClientSecret)
}

func missing(idVariable, id, secretVariable, secret string) error {
	var variables []string
	if id == "" {
		variables = append(variables, idVariable)
	}
	if secret == "" {
		variables = append(variables, secretVariable)
	}
	if len(variables) == 0 {
		return nil
	}

	return &MissingSettingsError{Variables: variables}
}
