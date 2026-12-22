package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// StripeSubscriptionAPIVersion pins the response shapes that StripeSubscriptionClient reads.
	StripeSubscriptionAPIVersion = "2026-12-16.endive"

	// StripeCheckoutStatusExpired reports a session that can no longer accept payment.
	StripeCheckoutStatusExpired = "expired"

	stripeSubscriptionUserAgent     = "tyemirov-utils-billing/1.0"
	stripeHeaderVersion             = "Stripe-Version"
	stripeHeaderIdempotencyKey      = "Idempotency-Key"
	stripeEnvironmentSandbox        = "sandbox"
	stripeEnvironmentProduction     = "production"
	stripeInvoicesEndpointPath      = "/v1/invoices"
	stripePaymentIntentsEndpoint    = "/v1/payment_intents"
	stripeDisputesEndpointPath      = "/v1/disputes"
	stripeInvoicePaymentStatusPaid  = "paid"
	stripeInvoicePaymentTypeIntent  = "payment_intent"
	stripePaymentIntentStatusSettle = "succeeded"
	stripeInvoiceLineSubscription   = "subscription_item_details"
	stripeQueryLimit                = "limit"
	stripeQueryExpand               = "expand[]"
	stripeQueryStartingAfter        = "starting_after"
	stripeInvoicePageSize           = "10"
	stripeMaximumPageSize           = "100"
)

var (
	ErrStripeAPIEnvironmentInvalid       = errors.New("billing.stripe.api.environment.invalid")
	ErrStripeAPIKeyEnvironmentMismatch   = errors.New("billing.stripe.api.key.environment_mismatch")
	ErrStripeAPIResponseInvalid          = errors.New("billing.stripe.api.response.invalid")
	ErrStripeAPISubscriptionNotFound     = errors.New("billing.stripe.api.subscription.not_found")
	ErrStripeAPIPaidInvoiceNotFound      = errors.New("billing.stripe.api.paid_invoice.not_found")
	ErrStripeSubscriptionCheckoutInvalid = errors.New("billing.stripe.subscription_checkout.invalid")
)

var stripeKeyPrefixesByEnvironment = map[string][]string{
	stripeEnvironmentSandbox:    {"sk_test_", "rk_test_"},
	stripeEnvironmentProduction: {"sk_live_", "rk_live_"},
}

// StripeSubscriptionClient reads and creates Stripe subscription evidence for
// applications that own checkout records and entitlement decisions. It retains
// provider facts and does not decide when a payment permits access.
type StripeSubscriptionClient struct {
	api *stripeAPIClient
}

// StripeSubscriptionCheckoutInput describes one hosted subscription checkout.
// Metadata is attached to both the session and its subscription. CancelURL and
// Locale are optional.
type StripeSubscriptionCheckoutInput struct {
	PriceID         string
	SuccessURL      string
	CancelURL       string
	Locale          string
	Metadata        map[string]string
	ManagedPayments bool
	IdempotencyKey  string
}

// StripeSubscriptionCheckoutSession is the current state of a hosted checkout.
// URL is empty after the session completes or expires.
type StripeSubscriptionCheckoutSession struct {
	ID             string
	URL            string
	Status         string
	PaymentStatus  string
	CustomerID     string
	SubscriptionID string
	Metadata       map[string]string
	ExpiresAt      time.Time
}

// StripeSubscription is the current provider state of one subscription.
type StripeSubscription struct {
	ID                string
	CustomerID        string
	Status            string
	StartedAt         time.Time
	CancelAtPeriodEnd bool
	Metadata          map[string]string
}

// StripePaidInvoice is the evidence for one paid subscription period. Payments
// is empty when a zero-amount invoice needed no payment.
type StripePaidInvoice struct {
	ID             string
	SubscriptionID string
	CustomerID     string
	Currency       string
	AmountPaid     int64
	CreatedAt      time.Time
	Lines          []StripeInvoiceLine
	Payments       []StripeInvoicePayment
}

// StripeInvoiceLine is one billed price and its service period.
type StripeInvoiceLine struct {
	PriceID     string
	Amount      int64
	Quantity    int64
	PeriodStart time.Time
	PeriodEnd   time.Time
}

// StripeInvoicePayment is one settled Stripe payment for an invoice.
// DisputeStatuses retains every dispute status, including won disputes.
type StripeInvoicePayment struct {
	PaymentIntentID string
	ChargeID        string
	AmountPaid      int64
	AmountRefunded  int64
	DisputeStatuses []string
}

type stripeSubscriptionSessionResponse struct {
	ID             string            `json:"id"`
	URL            string            `json:"url"`
	Mode           string            `json:"mode"`
	Status         string            `json:"status"`
	PaymentStatus  string            `json:"payment_status"`
	CustomerID     string            `json:"customer"`
	SubscriptionID string            `json:"subscription"`
	Metadata       map[string]string `json:"metadata"`
	ExpiresAt      int64             `json:"expires_at"`
}

type stripeSubscriptionResponse struct {
	ID                string            `json:"id"`
	CustomerID        string            `json:"customer"`
	Status            string            `json:"status"`
	StartDate         int64             `json:"start_date"`
	CancelAtPeriodEnd bool              `json:"cancel_at_period_end"`
	Metadata          map[string]string `json:"metadata"`
}

type stripeListResponse[Item any] struct {
	Data    []Item `json:"data"`
	HasMore bool   `json:"has_more"`
}

type stripeInvoiceResponse struct {
	ID         string `json:"id"`
	CustomerID string `json:"customer"`
	Currency   string `json:"currency"`
	AmountPaid int64  `json:"amount_paid"`
	Created    int64  `json:"created"`
	Parent     struct {
		SubscriptionDetails struct {
			SubscriptionID string `json:"subscription"`
		} `json:"subscription_details"`
	} `json:"parent"`
	Lines    stripeListResponse[stripeInvoiceLineResponse]     `json:"lines"`
	Payments *stripeListResponse[stripeInvoicePaymentResponse] `json:"payments"`
}

type stripeInvoiceLineResponse struct {
	ID     string `json:"id"`
	Parent struct {
		Type string `json:"type"`
	} `json:"parent"`
	Amount   int64 `json:"amount"`
	Quantity int64 `json:"quantity"`
	Period   struct {
		Start int64 `json:"start"`
		End   int64 `json:"end"`
	} `json:"period"`
	Pricing struct {
		PriceDetails struct {
			PriceID string `json:"price"`
		} `json:"price_details"`
	} `json:"pricing"`
}

type stripeInvoicePaymentResponse struct {
	Status     string `json:"status"`
	AmountPaid int64  `json:"amount_paid"`
	Payment    struct {
		Type            string `json:"type"`
		PaymentIntentID string `json:"payment_intent"`
	} `json:"payment"`
}

type stripePaymentIntentResponse struct {
	Status       string `json:"status"`
	LatestCharge struct {
		ID             string `json:"id"`
		AmountRefunded int64  `json:"amount_refunded"`
		Disputed       bool   `json:"disputed"`
	} `json:"latest_charge"`
}

type stripeDisputeResponse struct {
	Status string `json:"status"`
}

// NewStripeSubscriptionClient validates that apiKey belongs to environment,
// which is "sandbox" or "production". An empty baseURL uses the Stripe API. A
// nil httpClient uses the shared direct HTTP transport.
func NewStripeSubscriptionClient(environment, apiKey, baseURL string, httpClient *http.Client) (*StripeSubscriptionClient, error) {
	keyPrefixes, known := stripeKeyPrefixesByEnvironment[strings.ToLower(strings.TrimSpace(environment))]
	if !known {
		return nil, fmt.Errorf("%w: %q", ErrStripeAPIEnvironmentInvalid, environment)
	}
	api, err := newStripeAPIClient(apiKey, httpClient)
	if err != nil {
		return nil, fmt.Errorf("create Stripe subscription client: %w", err)
	}
	if !strings.HasPrefix(api.apiKey, keyPrefixes[0]) && !strings.HasPrefix(api.apiKey, keyPrefixes[1]) {
		return nil, ErrStripeAPIKeyEnvironmentMismatch
	}
	if baseURL = strings.TrimSpace(baseURL); baseURL != "" {
		api.baseURL = baseURL
	}
	return &StripeSubscriptionClient{api: api}, nil
}

// CreateCheckoutSession creates one hosted subscription checkout. It does not
// repeat an uncertain creation. After a connection loss, repeat the call with
// the same input and IdempotencyKey to recover the original session. Stripe
// replays a stored HTTP 500 response for the same key, so that call cannot
// recover the session. Reconcile the original outcome before using a new key.
func (client *StripeSubscriptionClient) CreateCheckoutSession(ctx context.Context, input StripeSubscriptionCheckoutInput) (StripeSubscriptionCheckoutSession, error) {
	form, err := stripeSubscriptionCheckoutForm(input)
	if err != nil {
		return StripeSubscriptionCheckoutSession{}, err
	}
	response := stripeSubscriptionSessionResponse{}
	headers := map[string]string{stripeHeaderIdempotencyKey: strings.TrimSpace(input.IdempotencyKey)}
	if err = client.request(ctx, http.MethodPost, stripeCheckoutSessionsEndpointPath, form, headers, &response); err != nil {
		return StripeSubscriptionCheckoutSession{}, fmt.Errorf("create Stripe checkout: %w", err)
	}
	return stripeSubscriptionSession(response, response.ID)
}

// GetCheckoutSession reads the current state of one subscription checkout.
func (client *StripeSubscriptionClient) GetCheckoutSession(ctx context.Context, sessionID string) (StripeSubscriptionCheckoutSession, error) {
	return client.checkoutSession(ctx, http.MethodGet, sessionID, "")
}

// ExpireCheckoutSession prevents payment through an open checkout.
func (client *StripeSubscriptionClient) ExpireCheckoutSession(ctx context.Context, sessionID string) (StripeSubscriptionCheckoutSession, error) {
	return client.checkoutSession(ctx, http.MethodPost, sessionID, "/expire")
}

// GetSubscription reads the current state of one subscription.
func (client *StripeSubscriptionClient) GetSubscription(ctx context.Context, subscriptionID string) (StripeSubscription, error) {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return StripeSubscription{}, ErrStripeAPISubscriptionNotFound
	}
	response := stripeSubscriptionResponse{}
	path := stripeSubscriptionsEndpointPath + "/" + url.PathEscape(subscriptionID)
	if err := client.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return StripeSubscription{}, fmt.Errorf("read Stripe subscription %s: %w", subscriptionID, err)
	}
	if response.ID != subscriptionID {
		return StripeSubscription{}, fmt.Errorf("%w: subscription %s", ErrStripeAPIResponseInvalid, subscriptionID)
	}
	return StripeSubscription{
		ID: response.ID, CustomerID: response.CustomerID, Status: response.Status,
		StartedAt: parseStripeUnixTimestamp(response.StartDate), CancelAtPeriodEnd: response.CancelAtPeriodEnd, Metadata: response.Metadata,
	}, nil
}

// GetLatestPaidInvoice reads the newest paid invoice with a subscription line
// whose service period includes coveredAt. The result has every billed line,
// settled payment, refund, and dispute. One-off items and credits do not cover a
// period, so an invoice with only those lines is skipped. A subscription period
// can advance while its renewal remains unpaid, so paid access must use this
// invoice. ErrStripeAPIPaidInvoiceNotFound reports that no paid invoice covers
// coveredAt. An invoice with any amount paid outside Stripe is rejected.
func (client *StripeSubscriptionClient) GetLatestPaidInvoice(ctx context.Context, subscriptionID string, coveredAt time.Time) (StripePaidInvoice, error) {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return StripePaidInvoice{}, ErrStripeAPISubscriptionNotFound
	}
	query := url.Values{
		"subscription": {subscriptionID}, "status": {"paid"},
		stripeQueryLimit: {stripeInvoicePageSize}, stripeQueryExpand: {"data.payments"},
	}
	for {
		// Stripe returns the most recently created invoices first.
		invoices := stripeListResponse[stripeInvoiceResponse]{}
		if err := client.request(ctx, http.MethodGet, stripeInvoicesEndpointPath, query, nil, &invoices); err != nil {
			return StripePaidInvoice{}, fmt.Errorf("list paid Stripe invoices for %s: %w", subscriptionID, err)
		}
		for _, response := range invoices.Data {
			if response.ID == "" || response.Parent.SubscriptionDetails.SubscriptionID != subscriptionID {
				return StripePaidInvoice{}, fmt.Errorf("%w: paid invoice for %s", ErrStripeAPIResponseInvalid, subscriptionID)
			}
			lines, err := client.invoiceLines(ctx, response)
			if err != nil {
				return StripePaidInvoice{}, fmt.Errorf("read lines for Stripe invoice %s: %w", response.ID, err)
			}
			if stripeSubscriptionLineCovers(lines, coveredAt) {
				return client.paidInvoice(ctx, response, lines)
			}
		}
		if !invoices.HasMore {
			return StripePaidInvoice{}, fmt.Errorf("%w: subscription %s", ErrStripeAPIPaidInvoiceNotFound, subscriptionID)
		}
		if len(invoices.Data) == 0 {
			return StripePaidInvoice{}, fmt.Errorf("%w: empty invoice page for %s", ErrStripeAPIResponseInvalid, subscriptionID)
		}
		query.Set(stripeQueryStartingAfter, invoices.Data[len(invoices.Data)-1].ID)
	}
}

// invoiceLines reads the lines that Stripe did not embed in the invoice.
func (client *StripeSubscriptionClient) invoiceLines(ctx context.Context, invoice stripeInvoiceResponse) ([]stripeInvoiceLineResponse, error) {
	page := invoice.Lines
	lines := page.Data
	path := stripeInvoicesEndpointPath + "/" + url.PathEscape(invoice.ID) + "/lines"
	for page.HasMore {
		if len(page.Data) == 0 || page.Data[len(page.Data)-1].ID == "" {
			return nil, fmt.Errorf("%w: incomplete line page", ErrStripeAPIResponseInvalid)
		}
		query := url.Values{stripeQueryLimit: {stripeMaximumPageSize}, stripeQueryStartingAfter: {page.Data[len(page.Data)-1].ID}}
		page = stripeListResponse[stripeInvoiceLineResponse]{}
		if err := client.request(ctx, http.MethodGet, path, query, nil, &page); err != nil {
			return nil, err
		}
		lines = append(lines, page.Data...)
	}
	return lines, nil
}

// stripeSubscriptionLineCovers excludes negative lines, which credit unused
// time. Stripe defines both period bounds as inclusive.
func stripeSubscriptionLineCovers(lines []stripeInvoiceLineResponse, coveredAt time.Time) bool {
	for _, line := range lines {
		if line.Parent.Type == stripeInvoiceLineSubscription && line.Amount >= 0 &&
			!coveredAt.Before(time.Unix(line.Period.Start, 0)) && !coveredAt.After(time.Unix(line.Period.End, 0)) {
			return true
		}
	}
	return false
}

func (client *StripeSubscriptionClient) paidInvoice(ctx context.Context, response stripeInvoiceResponse, lines []stripeInvoiceLineResponse) (StripePaidInvoice, error) {
	if response.Payments == nil || response.Payments.HasMore {
		return StripePaidInvoice{}, fmt.Errorf("%w: payments for invoice %s", ErrStripeAPIResponseInvalid, response.ID)
	}
	invoice := StripePaidInvoice{
		ID: response.ID, SubscriptionID: response.Parent.SubscriptionDetails.SubscriptionID, CustomerID: response.CustomerID, Currency: response.Currency,
		AmountPaid: response.AmountPaid, CreatedAt: parseStripeUnixTimestamp(response.Created),
	}
	for _, line := range lines {
		invoice.Lines = append(invoice.Lines, StripeInvoiceLine{
			PriceID: line.Pricing.PriceDetails.PriceID, Amount: line.Amount, Quantity: line.Quantity,
			PeriodStart: parseStripeUnixTimestamp(line.Period.Start), PeriodEnd: parseStripeUnixTimestamp(line.Period.End),
		})
	}
	settledAmount := int64(0)
	for _, payment := range response.Payments.Data {
		if payment.Status != stripeInvoicePaymentStatusPaid {
			continue
		}
		settled, err := client.settledPayment(ctx, payment)
		if err != nil {
			return StripePaidInvoice{}, fmt.Errorf("read payment for Stripe invoice %s: %w", response.ID, err)
		}
		invoice.Payments = append(invoice.Payments, settled)
		settledAmount += settled.AmountPaid
	}
	// Stripe includes amounts paid outside Stripe in amount_paid.
	if settledAmount < invoice.AmountPaid {
		return StripePaidInvoice{}, fmt.Errorf("%w: paid invoice %s has %d of %d settled", ErrStripeAPIResponseInvalid, response.ID, settledAmount, invoice.AmountPaid)
	}
	return invoice, nil
}

func (client *StripeSubscriptionClient) settledPayment(ctx context.Context, payment stripeInvoicePaymentResponse) (StripeInvoicePayment, error) {
	intentID := payment.Payment.PaymentIntentID
	if payment.Payment.Type != stripeInvoicePaymentTypeIntent || intentID == "" {
		return StripeInvoicePayment{}, fmt.Errorf("%w: payment type %q", ErrStripeAPIResponseInvalid, payment.Payment.Type)
	}
	intent := stripePaymentIntentResponse{}
	path := stripePaymentIntentsEndpoint + "/" + url.PathEscape(intentID)
	if err := client.request(ctx, http.MethodGet, path, url.Values{stripeQueryExpand: {"latest_charge"}}, nil, &intent); err != nil {
		return StripeInvoicePayment{}, err
	}
	if intent.Status != stripePaymentIntentStatusSettle || intent.LatestCharge.ID == "" {
		return StripeInvoicePayment{}, fmt.Errorf("%w: payment intent %s", ErrStripeAPIResponseInvalid, intentID)
	}
	settled := StripeInvoicePayment{
		PaymentIntentID: intentID, ChargeID: intent.LatestCharge.ID,
		AmountPaid: payment.AmountPaid, AmountRefunded: intent.LatestCharge.AmountRefunded,
	}
	if !intent.LatestCharge.Disputed {
		return settled, nil
	}
	disputes := stripeListResponse[stripeDisputeResponse]{}
	query := url.Values{"payment_intent": {intentID}, stripeQueryLimit: {stripeMaximumPageSize}}
	if err := client.request(ctx, http.MethodGet, stripeDisputesEndpointPath, query, nil, &disputes); err != nil {
		return StripeInvoicePayment{}, err
	}
	if len(disputes.Data) == 0 || disputes.HasMore {
		return StripeInvoicePayment{}, fmt.Errorf("%w: disputes for %s", ErrStripeAPIResponseInvalid, intentID)
	}
	for _, dispute := range disputes.Data {
		settled.DisputeStatuses = append(settled.DisputeStatuses, dispute.Status)
	}
	return settled, nil
}

func (client *StripeSubscriptionClient) checkoutSession(ctx context.Context, method, sessionID, action string) (StripeSubscriptionCheckoutSession, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return StripeSubscriptionCheckoutSession{}, ErrStripeAPICheckoutSessionNotFound
	}
	response := stripeSubscriptionSessionResponse{}
	path := stripeCheckoutSessionsEndpointPath + "/" + url.PathEscape(sessionID) + action
	if err := client.request(ctx, method, path, nil, nil, &response); err != nil {
		return StripeSubscriptionCheckoutSession{}, fmt.Errorf("read Stripe checkout %s: %w", sessionID, err)
	}
	return stripeSubscriptionSession(response, sessionID)
}

func (client *StripeSubscriptionClient) request(ctx context.Context, method, path string, form url.Values, headers map[string]string, response any) error {
	requestHeaders := map[string]string{stripeHeaderUserAgent: stripeSubscriptionUserAgent, stripeHeaderVersion: StripeSubscriptionAPIVersion}
	for name, value := range headers {
		requestHeaders[name] = value
	}
	return client.api.doFormRequestWithHeaders(ctx, method, path, form, requestHeaders, response)
}

func stripeSubscriptionSession(response stripeSubscriptionSessionResponse, sessionID string) (StripeSubscriptionCheckoutSession, error) {
	if response.ID == "" || response.ID != sessionID || response.Mode != stripeCheckoutModeSubscription {
		return StripeSubscriptionCheckoutSession{}, fmt.Errorf("%w: checkout session %q", ErrStripeAPIResponseInvalid, sessionID)
	}
	return StripeSubscriptionCheckoutSession{
		ID: response.ID, URL: response.URL, Status: response.Status, PaymentStatus: response.PaymentStatus,
		CustomerID: response.CustomerID, SubscriptionID: response.SubscriptionID,
		Metadata: response.Metadata, ExpiresAt: parseStripeUnixTimestamp(response.ExpiresAt),
	}, nil
}

func stripeSubscriptionCheckoutForm(input StripeSubscriptionCheckoutInput) (url.Values, error) {
	priceID := strings.TrimSpace(input.PriceID)
	if priceID == "" || strings.TrimSpace(input.IdempotencyKey) == "" {
		return nil, fmt.Errorf("%w: price and idempotency key are required", ErrStripeSubscriptionCheckoutInvalid)
	}
	if _, err := normalizeStripeProviderURL("success_url", input.SuccessURL); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStripeSubscriptionCheckoutInvalid, err)
	}
	form := url.Values{
		"mode":                    {stripeCheckoutModeSubscription},
		"line_items[0][price]":    {priceID},
		"line_items[0][quantity]": {stripeCheckoutSessionQuantity},
		"success_url":             {strings.TrimSpace(input.SuccessURL)},
	}
	if cancelURL := strings.TrimSpace(input.CancelURL); cancelURL != "" {
		if _, err := normalizeStripeProviderURL("cancel_url", cancelURL); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrStripeSubscriptionCheckoutInvalid, err)
		}
		form.Set("cancel_url", cancelURL)
	}
	if locale := strings.TrimSpace(input.Locale); locale != "" {
		form.Set("locale", locale)
	}
	if input.ManagedPayments {
		form.Set("managed_payments[enabled]", "true")
	}
	for key, value := range formatStripeMetadata(input.Metadata) {
		form.Set("metadata["+key+"]", value)
		form.Set("subscription_data[metadata]["+key+"]", value)
	}
	return form, nil
}
