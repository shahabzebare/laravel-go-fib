package fib

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/numeric"
)

// Currency is a currency of a payout. The values come from unofficial packages.
type Currency string

// The currencies.
const (
	CurrencyIQD Currency = "IQD"
	CurrencyUSD Currency = "USD"
	CurrencyEUR Currency = "EUR"
)

// NewPayout describes a payout to create. Every field but Description is
// required. Printing it, or encoding it as JSON, never shows the IBAN.
//
// Experimental: FIB has no public docs for payouts. The calls come from
// unofficial packages, so this can change.
type NewPayout struct {
	// Amount is in Currency.
	Amount numeric.Decimal `json:"amount"`
	// Currency has no default, so that an amount is never sent in the wrong
	// one.
	Currency Currency `json:"currency"`
	// IBAN is the account that receives the money. It may hold spaces.
	IBAN string `json:"-"`
	// Description says what the payout is for.
	Description string `json:"description"`
}

// Format hides the receiver's IBAN and the description from every fmt verb.
func (p NewPayout) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "fib.NewPayout{Amount:%s Currency:%s [the rest is hidden]}", p.Amount, p.Currency)
}

// CreatedPayout is a payout that sends no money until
// [Client.AuthorizePayout]. Save its ID before you authorize it.
//
// Experimental: see [NewPayout].
type CreatedPayout struct {
	ID string `json:"payoutId"`
}

// PayoutStatus is the state of a payout. FIB could send others than the ones
// below, so treat money as sent only when the status is [PayoutAuthorized].
type PayoutStatus string

// The statuses that unofficial packages know.
const (
	PayoutCreated    PayoutStatus = "CREATED"
	PayoutAuthorized PayoutStatus = "AUTHORIZED"
	PayoutFailed     PayoutStatus = "FAILED"
)

// Payout is what FIB says about a payout. Printing it, or encoding it as JSON,
// never shows the IBAN or the reason of a failure.
//
// Experimental: see [NewPayout].
type Payout struct {
	ID     string       `json:"payoutId"`
	Status PayoutStatus `json:"status"`
	// Amount is nil when FIB didn't send one that can be read.
	Amount   *numeric.Decimal `json:"amount"`
	Currency Currency         `json:"currency"`
	// IBAN is the account that receives the money.
	IBAN        string `json:"-"`
	Description string `json:"description"`
	// The dates are nil when FIB didn't send one that can be read.
	AuthorizedAt *time.Time `json:"authorizedAt"`
	FailedAt     *time.Time `json:"failedAt"`
	// FailureReason is FIB's own text, which could hold personal data.
	FailureReason string `json:"-"`
}

// Format prints only the ID, the status and the amount, for every fmt verb.
func (p Payout) Format(f fmt.State, _ rune) {
	amount := "unknown"
	if p.Amount != nil {
		amount = p.Amount.String()
	}
	_, _ = fmt.Fprintf(f, "fib.Payout{ID:%s Status:%s Amount:%s Currency:%s [the rest is hidden]}", p.ID, p.Status, amount, p.Currency)
}

// CreatePayout creates a payout, which sends no money yet. It's sent once: when
// the error matches [ErrResultUnknown], FIB may hold a payout whose ID you
// don't know. Only authorize a payout whose ID you saved.
//
// Experimental: see [NewPayout].
func (c *Client) CreatePayout(ctx context.Context, payout NewPayout) (*CreatedPayout, error) {
	body, err := payout.body()
	if err != nil {
		return nil, err
	}

	create := call{operation: "create payout", method: http.MethodPost, path: "/protected/v1/payouts", body: body}
	res, err := c.connection.send(ctx, create)
	if err != nil {
		return nil, err
	}

	answer, err := res.JSON[struct {
		ID text `json:"payoutId"`
	}]()
	if err != nil || !isID(string(answer.ID)) {
		return nil, invalidAnswer(res, create)
	}

	return &CreatedPayout{ID: string(answer.ID)}, nil
}

// AuthorizePayout tells FIB to send the money of a payout. This moves real
// money, and there's no call to undo it.
//
// It's sent once. When the error matches [ErrResultUnknown], the money may be
// on its way: call [Client.CheckPayout] before you authorize again.
//
// Experimental: see [NewPayout].
func (c *Client) AuthorizePayout(ctx context.Context, id string) error {
	_, err := c.sendWithID(ctx, "payout ID", id, call{operation: "authorize payout", method: http.MethodPost, path: "/protected/v1/payouts/{id}/authorize"})

	return err
}

var payoutCall = call{operation: "payout status", method: http.MethodGet, path: "/protected/v1/payouts/{id}", repeatable: true}

// CheckPayout asks FIB for the status of a payout.
//
// Experimental: see [NewPayout].
func (c *Client) CheckPayout(ctx context.Context, id string) (*Payout, error) {
	res, err := c.sendWithID(ctx, "payout ID", id, payoutCall)
	if err != nil {
		return nil, err
	}

	answer, err := res.JSON[struct {
		Status        text           `json:"status"`
		Amount        jsontext.Value `json:"amount"`
		IBAN          text           `json:"targetAccountIban"`
		Description   text           `json:"description"`
		AuthorizedAt  jsontext.Value `json:"authorizedAt"`
		FailedAt      jsontext.Value `json:"failedAt"`
		FailureReason text           `json:"failureReason"`
	}]()
	if err != nil || answer.Status == "" {
		return nil, invalidAnswer(res, payoutCall)
	}

	payout := &Payout{
		ID:            id,
		Status:        PayoutStatus(answer.Status),
		IBAN:          string(answer.IBAN),
		Description:   string(answer.Description),
		AuthorizedAt:  readDate(answer.AuthorizedAt),
		FailedAt:      readDate(answer.FailedAt),
		FailureReason: string(answer.FailureReason),
	}
	// The status is what tells an application not to pay twice, so an odd
	// amount doesn't hide it.
	payout.Amount, payout.Currency = readMoney(answer.Amount)

	return payout, nil
}

// payoutBody is the JSON that creates a payout.
type payoutBody struct {
	Amount struct {
		Amount   jsontext.Value `json:"amount"`
		Currency Currency       `json:"currency"`
	} `json:"amount"`
	TargetAccountIBAN string `json:"targetAccountIban"`
	Description       string `json:"description,omitempty"`
}

// body checks the payout and returns what to send. FIB is left to refuse the
// rest, because it doesn't document any limits.
func (p NewPayout) body() (*payoutBody, error) {
	if p.Amount.Sign() <= 0 {
		return nil, &InvalidInputError{Field: "amount", Problem: "must be above zero"}
	}
	if p.Currency == "" {
		return nil, &InvalidInputError{Field: "currency", Problem: "is missing"}
	}
	iban := strings.ReplaceAll(p.IBAN, " ", "")
	if !isIBAN(iban) {
		return nil, &InvalidInputError{Field: "IBAN", Problem: "isn't valid"}
	}

	body := &payoutBody{TargetAccountIBAN: iban, Description: p.Description}
	body.Amount.Amount = jsonNumber(p.Amount)
	body.Amount.Currency = p.Currency

	return body, nil
}

// jsonNumber writes d as a JSON number with every digit. A Decimal encodes
// itself as text, but the unofficial packages send payouts as numbers. Zeros at
// the end are left out, so 5000.00 from a database column becomes 5000.
func jsonNumber(d numeric.Decimal) jsontext.Value {
	number := d.String()
	if strings.Contains(number, ".") {
		number = strings.TrimRight(strings.TrimRight(number, "0"), ".")
	}

	return jsontext.Value(number)
}

var ibanPattern = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)

// iraqiIBAN is how many characters an IBAN from Iraq has.
const iraqiIBAN = 23

// isIBAN reports whether iban has the form and the check digits of an IBAN.
// The check finds every single wrong character.
func isIBAN(iban string) bool {
	if !ibanPattern.MatchString(iban) || strings.HasPrefix(iban, "IQ") && len(iban) != iraqiIBAN {
		return false
	}

	// The number to divide has the first four characters at the end, and
	// letters count from A = 10 to Z = 35.
	remainder := 0
	for _, char := range iban[4:] + iban[:4] {
		if char >= 'A' {
			remainder = (remainder*100 + int(char-'A') + 10) % 97
		} else {
			remainder = (remainder*10 + int(char-'0')) % 97
		}
	}

	return remainder == 1
}

// readMoney returns the amount in FIB's answer, which may be a number or text,
// or nil if there's none that can be read.
func readMoney(data jsontext.Value) (*numeric.Decimal, Currency) {
	var money struct {
		Amount   jsontext.Value `json:"amount"`
		Currency text           `json:"currency"`
	}
	if json.Unmarshal(data, &money) != nil {
		return nil, ""
	}

	var amount *numeric.Decimal
	if json.Unmarshal(money.Amount, &amount) != nil {
		amount = nil
	}

	return amount, Currency(money.Currency)
}

// unixSeconds matches a date in seconds, with or without a fraction. A date in
// milliseconds has more digits.
var unixSeconds = regexp.MustCompile(`^([1-9][0-9]{0,10})(?:\.[0-9]+)?$`)

// readDate returns a date that's ISO 8601 text or Unix seconds, because
// unofficial packages show both. It returns nil if there's none that can be
// read.
func readDate(data jsontext.Value) *time.Time {
	if match := unixSeconds.FindSubmatch(data); match != nil {
		seconds, err := strconv.ParseInt(string(match[1]), 10, 64)
		if err != nil {
			return nil
		}

		return new(time.Unix(seconds, 0).UTC())
	}

	var date text
	if json.Unmarshal(data, &date) != nil {
		return nil
	}

	return date.time()
}
