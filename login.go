package fib

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
	"go.laravel.com/web"
)

// The answers of [Client.CheckLogin] that aren't failures.
var (
	// ErrLoginNotConfirmed means that FIB has no details to give yet. FIB
	// doesn't document this answer, so a login that the customer refused can
	// look the same.
	ErrLoginNotConfirmed = errors.New("fib: the customer hasn't confirmed the login yet")
	// ErrNoLogin means that the visitor's session has no login to check. It
	// was never started, it already gave its details, or it expired.
	ErrNoLogin = errors.New("fib: the session has no login that waits for the customer")
)

// loginKey is where the session keeps the login that waits.
const loginKey = "fib_login"

// pendingLogin is what the session keeps. The code gives access to the
// customer's details, so it never goes to the browser.
type pendingLogin struct {
	Code       string     `json:"code"`
	ValidUntil *time.Time `json:"valid_until"`
}

// StartedLogin is a login that waits for the customer. It leaves out FIB's
// login code, which stays in the session.
type StartedLogin struct {
	// QRCode is an image as a data URL.
	QRCode string `json:"qrCode"`
	// The links open one of FIB's apps on a phone.
	PersonalAppLink  string `json:"personalAppLink"`
	BusinessAppLink  string `json:"businessAppLink"`
	CorporateAppLink string `json:"corporateAppLink"`
	// RedirectionURL is empty when FIB sent none. FIB doesn't document what
	// it's for.
	RedirectionURL string `json:"redirectionUrl"`
	// ValidUntil is when the login expires. It's nil when FIB didn't send a
	// date that can be read.
	ValidUntil *time.Time `json:"validUntil"`
}

// Person is who confirmed a login, as FIB describes them. A field other than
// IBAN is empty when FIB didn't send it as text. Printing a Person, or encoding
// it as JSON, never shows the details.
type Person struct {
	Name string `json:"-"`
	// IBAN is never empty.
	IBAN string `json:"-"`
	// DateOfBirth, PhoneNumber and Gender are FIB's own text, because FIB
	// doesn't document how it writes them.
	DateOfBirth string `json:"-"`
	PhoneNumber string `json:"-"`
	Gender      string `json:"-"`
}

// Format hides the person from every fmt verb.
func (Person) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "fib.Person{[hidden]}")
}

// StartLogin starts a login with FIB, and keeps its code in the visitor's
// session for [Client.CheckLogin]. A login that already waited in the session
// is replaced. The route needs a session, as the web routes have.
//
// It's sent once: when the error matches [ErrResultUnknown], starting a new
// login is safe, because the customer never saw the first one.
func (c *Client) StartLogin(r *web.Request) (*StartedLogin, error) {
	// This panics on a route without a session, before anything is sent.
	session := r.Session()

	start := call{operation: "start login", method: http.MethodPost, path: "/external/v1/sso"}
	res, err := c.connection.sendLogin(r, start)
	if err != nil {
		return nil, err
	}

	answer, err := res.JSON[struct {
		Code             text `json:"ssoAuthorizationCode"`
		QRCode           text `json:"qrCode"`
		PersonalAppLink  text `json:"personalAppLink"`
		BusinessAppLink  text `json:"businessAppLink"`
		CorporateAppLink text `json:"corporateAppLink"`
		RedirectionURL   text `json:"redirectionUrl"`
		ValidUntil       text `json:"validUntil"`
	}]()
	if err != nil || !isID(string(answer.Code)) {
		return nil, invalidAnswer(res, start)
	}

	validUntil := answer.ValidUntil.time()
	session.Put(loginKey, pendingLogin{Code: string(answer.Code), ValidUntil: validUntil})

	return &StartedLogin{
		QRCode:           string(answer.QRCode),
		PersonalAppLink:  string(answer.PersonalAppLink),
		BusinessAppLink:  string(answer.BusinessAppLink),
		CorporateAppLink: string(answer.CorporateAppLink),
		RedirectionURL:   string(answer.RedirectionURL),
		ValidUntil:       validUntil,
	}, nil
}

// CheckLogin asks FIB who confirmed the login that the visitor's session
// started. The login's code comes only from the session, never from the
// request.
//
// The error matches [ErrLoginNotConfirmed] while the customer hasn't confirmed,
// and [ErrNoLogin] when there's nothing left to wait for. CheckLogin gives the
// details once, and then removes the login from the session.
func (c *Client) CheckLogin(r *web.Request) (*Person, error) {
	session := r.Session()
	login, ok := session.Value[pendingLogin](loginKey)
	if !ok || !isID(login.Code) {
		return nil, ErrNoLogin
	}

	person, err := c.loginDetails(r, login.Code)
	if err == nil {
		session.Forget(loginKey)

		return person, nil
	}
	// The customer may confirm at the last moment, so a login expires only
	// after FIB was asked.
	if errors.Is(err, ErrLoginNotConfirmed) && login.ValidUntil != nil && !date.Now(r).Before(*login.ValidUntil) {
		session.Forget(loginKey)

		return nil, ErrNoLogin
	}

	return nil, err
}

var loginCall = call{operation: "login details", method: http.MethodGet, path: "/external/v1/sso/{code}/details", repeatable: true}

// loginDetails asks FIB for the person behind a login.
func (c *Client) loginDetails(ctx context.Context, code string) (*Person, error) {
	details := loginCall
	details.parameters = []any{"code", code}

	res, err := c.connection.sendLogin(ctx, details)
	// FIB doesn't document its answer while the customer hasn't confirmed. An
	// unofficial package takes 404, 202 and an empty answer for it.
	if failed, ok := errors.AsType[*APIError](err); ok && failed.Status == http.StatusNotFound {
		return nil, ErrLoginNotConfirmed
	}
	if err != nil {
		return nil, err
	}
	if res.Status == http.StatusAccepted {
		return nil, ErrLoginNotConfirmed
	}

	return readPerson(res)
}

// readPerson returns the person in FIB's answer.
func readPerson(res *httpclient.Response) (*Person, error) {
	if len(res.Body) == 0 {
		return nil, ErrLoginNotConfirmed
	}

	var answer struct {
		Name        text `json:"name"`
		IBAN        text `json:"iban"`
		DateOfBirth text `json:"dateOfBirth"`
		PhoneNumber text `json:"phoneNumber"`
		Gender      text `json:"gender"`
		// An unofficial package shows this name with a capital.
		UpperGender text `json:"Gender"`
	}
	if json.Unmarshal(res.Body, &answer) != nil {
		return nil, invalidAnswer(res, loginCall)
	}

	person := Person{
		Name:        string(answer.Name),
		IBAN:        string(answer.IBAN),
		DateOfBirth: string(answer.DateOfBirth),
		PhoneNumber: string(answer.PhoneNumber),
		Gender:      string(answer.Gender),
	}
	if person.Gender == "" {
		person.Gender = string(answer.UpperGender)
	}
	if person == (Person{}) {
		return nil, ErrLoginNotConfirmed
	}
	// Applications find the user by the IBAN. An empty one could match a user
	// who has none.
	if person.IBAN == "" {
		return nil, invalidAnswer(res, loginCall)
	}

	return &person, nil
}
