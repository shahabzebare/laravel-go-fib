package fib

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"go.laravel.com/httpclient"
)

// currency is the only one that FIB takes payments in.
const currency = "IQD"

// maxDescription is how many characters a payment's description may have.
const maxDescription = 50

// NewPayment describes a payment to create. Only Amount is required, and FIB
// never receives a field without a value.
type NewPayment struct {
	// Amount is in whole Iraqi dinars.
	Amount int64
	// Description is what the customer sees in the FIB app, in up to 50
	// characters.
	Description string
	// RedirectURI is where the customer goes after paying.
	RedirectURI string
	// ExpiresIn is how long the payment can be paid, in whole seconds.
	ExpiresIn time.Duration
	// RefundableFor is how long the payment can be refunded, in whole seconds.
	RefundableFor time.Duration
	// ExtraData is sent to FIB with the payment.
	ExtraData []ExtraData
	// Category is the kind of payment. FIB doesn't document it.
	Category Category
}

// ExtraData is one of your own values in a [NewPayment].
type ExtraData struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Category is a kind of payment. The values come from unofficial packages, so
// test one on FIB's stage server before you rely on it.
type Category string

// The categories.
const (
	CategoryERP           Category = "ERP"
	CategoryPOS           Category = "POS"
	CategoryEcommerce     Category = "ECOMMERCE"
	CategoryUtility       Category = "UTILITY"
	CategoryPayroll       Category = "PAYROLL"
	CategorySupplier      Category = "SUPPLIER"
	CategoryLoan          Category = "LOAN"
	CategoryGovernment    Category = "GOVERNMENT"
	CategoryMiscellaneous Category = "MISCELLANEOUS"
	CategoryOther         Category = "OTHER"
)

// CreatedPayment is a payment that waits for the customer. Save its ID with
// the order, and show the customer the rest.
type CreatedPayment struct {
	ID string `json:"paymentId"`
	// ReadableCode is for typing into the FIB app when the customer can't scan
	// the QR code.
	ReadableCode string `json:"readableCode"`
	// QRCode is an image as a data URL.
	QRCode string `json:"qrCode"`
	// The links open one of FIB's apps on a phone.
	PersonalAppLink  string `json:"personalAppLink"`
	BusinessAppLink  string `json:"businessAppLink"`
	CorporateAppLink string `json:"corporateAppLink"`
	// ValidUntil is when the payment expires. It's nil when FIB didn't send a
	// date that can be read.
	ValidUntil *time.Time `json:"validUntil"`
}

// Status is the state of a payment. FIB could add others than the ones below,
// so treat a payment as paid only when its status is [StatusPaid].
type Status string

// The statuses that FIB is known to send.
const (
	StatusUnpaid          Status = "UNPAID"
	StatusPaid            Status = "PAID"
	StatusDeclined        Status = "DECLINED"
	StatusRefundRequested Status = "REFUND_REQUESTED"
	StatusRefunded        Status = "REFUNDED"
)

// DecliningReason says why a payment was declined.
type DecliningReason string

// The reasons that FIB is known to send.
const (
	DeclinedByServerFailure DecliningReason = "SERVER_FAILURE"
	DeclinedByExpiration    DecliningReason = "PAYMENT_EXPIRATION"
	DeclinedByCancellation  DecliningReason = "PAYMENT_CANCELLATION"
)

// Payment is what FIB says about a payment. A date is nil when FIB didn't send
// one that can be read.
type Payment struct {
	ID     string `json:"paymentId"`
	Status Status `json:"status"`
	// Amount is in whole Iraqi dinars.
	Amount          int64           `json:"amount"`
	PaidAt          *time.Time      `json:"paidAt"`
	DeclinedAt      *time.Time      `json:"declinedAt"`
	DecliningReason DecliningReason `json:"decliningReason"`
	ValidUntil      *time.Time      `json:"validUntil"`
	// PaidBy is nil until someone has paid. It's left out of JSON, because it
	// holds personal data.
	PaidBy *Payer `json:"-"`
}

// Payer is the person or business that paid. Printing it, or encoding it as
// JSON, never shows the name or the IBAN.
type Payer struct {
	Name string `json:"-"`
	IBAN string `json:"-"`
}

// Format hides the payer from every fmt verb.
func (Payer) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "fib.Payer{Name:[hidden] IBAN:[hidden]}")
}

// CreatePayment creates a payment. It's sent once: when the error matches
// [ErrResultUnknown], creating a new payment is safe, because the customer
// never saw the first one.
func (c *Client) CreatePayment(ctx context.Context, payment NewPayment) (*CreatedPayment, error) {
	body, err := payment.body(c.connection.cfg.CallbackURL)
	if err != nil {
		return nil, err
	}

	create := call{operation: "create payment", method: http.MethodPost, path: "/protected/v1/payments", body: body}
	res, err := c.connection.send(ctx, create)
	if err != nil {
		return nil, err
	}

	answer, err := res.JSON[struct {
		ID               text `json:"paymentId"`
		ReadableCode     text `json:"readableCode"`
		QRCode           text `json:"qrCode"`
		PersonalAppLink  text `json:"personalAppLink"`
		BusinessAppLink  text `json:"businessAppLink"`
		CorporateAppLink text `json:"corporateAppLink"`
		ValidUntil       text `json:"validUntil"`
	}]()
	if err != nil || !isID(string(answer.ID)) {
		return nil, invalidAnswer(res, create)
	}

	return &CreatedPayment{
		ID:               string(answer.ID),
		ReadableCode:     string(answer.ReadableCode),
		QRCode:           string(answer.QRCode),
		PersonalAppLink:  string(answer.PersonalAppLink),
		BusinessAppLink:  string(answer.BusinessAppLink),
		CorporateAppLink: string(answer.CorporateAppLink),
		ValidUntil:       answer.ValidUntil.time(),
	}, nil
}

var statusCall = call{operation: "payment status", method: http.MethodGet, path: "/protected/v1/payments/{id}/status", repeatable: true}

// CheckPayment asks FIB for the status of a payment.
func (c *Client) CheckPayment(ctx context.Context, id string) (*Payment, error) {
	res, err := c.sendWithID(ctx, "payment ID", id, statusCall)
	if err != nil {
		return nil, err
	}

	answer, err := res.JSON[struct {
		Status text `json:"status"`
		Amount struct {
			Amount   dinars `json:"amount"`
			Currency string `json:"currency"`
		} `json:"amount"`
		PaidAt          text           `json:"paidAt"`
		DeclinedAt      text           `json:"declinedAt"`
		DecliningReason text           `json:"decliningReason"`
		ValidUntil      text           `json:"validUntil"`
		PaidBy          jsontext.Value `json:"paidBy"`
	}]()
	// Applications compare the amount with the order's, so an answer without
	// one in dinars is an error, never an amount of 0.
	if err != nil || answer.Status == "" || !answer.Amount.Amount.known || answer.Amount.Currency != currency {
		return nil, invalidAnswer(res, statusCall)
	}

	return &Payment{
		ID:              id,
		Status:          Status(answer.Status),
		Amount:          answer.Amount.Amount.value,
		PaidAt:          answer.PaidAt.time(),
		DeclinedAt:      answer.DeclinedAt.time(),
		DecliningReason: DecliningReason(answer.DecliningReason),
		ValidUntil:      answer.ValidUntil.time(),
		PaidBy:          readPayer(answer.PaidBy),
	}, nil
}

// CancelPayment cancels a payment that nobody has paid yet. It's sent once:
// when the error matches [ErrResultUnknown], check the status before you
// cancel again.
func (c *Client) CancelPayment(ctx context.Context, id string) error {
	_, err := c.sendWithID(ctx, "payment ID", id, call{operation: "cancel payment", method: http.MethodPost, path: "/protected/v1/payments/{id}/cancel"})

	return err
}

// RefundPayment asks FIB to refund the full amount of a payment. A nil error
// means that FIB accepted the request, not that the money is back: the status
// becomes [StatusRefundRequested], and later [StatusRefunded]. It's sent once:
// when the error matches [ErrResultUnknown], check the status before you
// refund again.
func (c *Client) RefundPayment(ctx context.Context, id string) error {
	_, err := c.sendWithID(ctx, "payment ID", id, call{operation: "refund payment", method: http.MethodPost, path: "/protected/v1/payments/{id}/refund"})

	return err
}

// sendWithID sends a call whose path holds an ID. The field names the ID in
// errors.
func (c *Client) sendWithID(ctx context.Context, field, id string, call call) (*httpclient.Response, error) {
	if !isID(id) {
		return nil, &InvalidInputError{Field: field, Problem: "must be 1 to 128 letters, digits, - or _"}
	}
	call.parameters = []any{"id", id}

	return c.connection.send(ctx, call)
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// isID reports whether id can be the ID of a payment or a payout. Every ID is checked
// before it goes into an address.
func isID(id string) bool { return idPattern.MatchString(id) }

// paymentBody is the JSON that creates a payment.
type paymentBody struct {
	MonetaryValue struct {
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	} `json:"monetaryValue"`
	StatusCallbackURL string      `json:"statusCallbackUrl"`
	Description       string      `json:"description,omitempty"`
	RedirectURI       string      `json:"redirectUri,omitempty"`
	ExpiresIn         string      `json:"expiresIn,omitempty"`
	RefundableFor     string      `json:"refundableFor,omitempty"`
	ExtraData         []ExtraData `json:"extraData,omitempty"`
	Category          Category    `json:"category,omitempty"`
}

// body checks the payment and returns what to send. FIB has more limits than
// the ones here, but doesn't document them, so it's left to refuse the rest.
func (p NewPayment) body(callbackURL string) (*paymentBody, error) {
	if p.Amount <= 0 {
		return nil, &InvalidInputError{Field: "amount", Problem: "must be above zero"}
	}
	if count := utf8.RuneCountInString(p.Description); count > maxDescription {
		return nil, &InvalidInputError{Field: "description", Problem: fmt.Sprintf("has %d characters, and the limit is %d", count, maxDescription)}
	}
	expiresIn, ok := isoDuration(p.ExpiresIn)
	if !ok {
		return nil, &InvalidInputError{Field: "ExpiresIn duration", Problem: "must be a positive number of whole seconds"}
	}
	refundableFor, ok := isoDuration(p.RefundableFor)
	if !ok {
		return nil, &InvalidInputError{Field: "RefundableFor duration", Problem: "must be a positive number of whole seconds"}
	}

	body := &paymentBody{
		StatusCallbackURL: callbackURL,
		Description:       p.Description,
		RedirectURI:       p.RedirectURI,
		ExpiresIn:         expiresIn,
		RefundableFor:     refundableFor,
		ExtraData:         p.ExtraData,
		Category:          p.Category,
	}
	body.MonetaryValue.Amount = p.Amount
	body.MonetaryValue.Currency = currency

	return body, nil
}

// isoDuration writes d as an ISO 8601 duration, such as PT15M or PT48H, and
// zero as an empty string. It returns false when d can't be written in whole
// seconds.
func isoDuration(d time.Duration) (string, bool) {
	if d == 0 {
		return "", true
	}
	if d < 0 || d%time.Second != 0 {
		return "", false
	}

	duration := "PT"
	for _, unit := range []struct {
		length time.Duration
		letter string
	}{{time.Hour, "H"}, {time.Minute, "M"}, {time.Second, "S"}} {
		if count := d / unit.length; count > 0 {
			duration += strconv.FormatInt(int64(count), 10) + unit.letter
			d %= unit.length
		}
	}

	return duration, true
}

// text is a JSON string. Any other value leaves it empty, so an odd field
// doesn't spoil the rest of an answer.
type text string

func (t *text) UnmarshalJSON(data []byte) error {
	var value string
	if json.Unmarshal(data, &value) != nil {
		value = ""
	}
	*t = text(value)

	return nil
}

// time returns the date in t, or nil if there's none that can be read.
func (t text) time() *time.Time {
	date, err := time.Parse(time.RFC3339, string(t))
	if err != nil {
		return nil
	}

	return &date
}

// dinars is an amount that FIB sends as a number or as text, such as 5000 or
// "5000.00". It stays unknown if it isn't a whole number.
type dinars struct {
	value int64
	known bool
}

var wholeNumber = regexp.MustCompile(`^"?([0-9]+)(?:\.0+)?"?$`)

func (d *dinars) UnmarshalJSON(data []byte) error {
	*d = dinars{}
	if match := wholeNumber.FindSubmatch(data); match != nil {
		value, err := strconv.ParseInt(string(match[1]), 10, 64)
		*d = dinars{value: value, known: err == nil}
	}

	return nil
}

// readPayer returns the payer in FIB's answer, or nil if there's none.
func readPayer(data jsontext.Value) *Payer {
	// FIB's docs write the IBAN's name in both ways.
	var payer struct {
		Name      text `json:"name"`
		IBAN      text `json:"iban"`
		UpperIBAN text `json:"IBAN"`
	}
	if json.Unmarshal(data, &payer) != nil {
		return nil
	}
	iban := payer.IBAN
	if iban == "" {
		iban = payer.UpperIBAN
	}
	if payer.Name == "" && iban == "" {
		return nil
	}

	return &Payer{Name: string(payer.Name), IBAN: string(iban)}
}
