package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// PaddleTransactionStatusDraft reports a checkout without complete customer details.
	PaddleTransactionStatusDraft = "draft"
	// PaddleTransactionStatusReady reports a checkout that can accept payment.
	PaddleTransactionStatusReady = "ready"
	// PaddleTransactionStatusCanceled reports a transaction that can no longer accept payment.
	PaddleTransactionStatusCanceled = "canceled"
	// PaddleTransactionStatusPastDue reports a failed collection that Paddle can repeat.
	PaddleTransactionStatusPastDue = "past_due"

	paddleSubscriptionUserAgent     = "tyemirov-utils-billing/1.0"
	paddleSubscriptionsEndpointPath = "/subscriptions"
	paddlePaymentStatusCaptured     = "captured"
	paddlePaymentMethodChangeOrigin = "subscription_payment_method_change"
	paddleNewestTransactionsFirst   = "created_at[DESC]"
	// paddleTransactionPageSize is the documented maximum for transaction lists.
	paddleTransactionPageSize = "30"
)

var (
	ErrPaddleAPIKeyEnvironmentMismatch   = errors.New("billing.paddle.api.key.environment_mismatch")
	ErrPaddleAPIResponseInvalid          = errors.New("billing.paddle.api.response.invalid")
	ErrPaddleAPIPaidTransactionNotFound  = errors.New("billing.paddle.api.paid_transaction.not_found")
	ErrPaddleSubscriptionCheckoutInvalid = errors.New("billing.paddle.subscription_checkout.invalid")
)

// paddleKeyPrefixesByEnvironment identifies the environment of a current key.
// Paddle keys created before May 6, 2025 have no prefix.
var paddleKeyPrefixesByEnvironment = map[string]string{
	paddleEnvironmentSandbox:    "pdl_sdbx_",
	paddleEnvironmentProduction: "pdl_live_",
}

// PaddleSubscriptionClient creates and reads Paddle subscription evidence for
// applications that own checkout records and entitlement decisions. It retains
// provider facts and does not decide when a payment permits access.
type PaddleSubscriptionClient struct {
	api *paddleAPIClient
}

// PaddleSubscriptionCheckoutInput describes one subscription checkout.
// CheckoutURL is the page on an approved domain that opens Paddle.js. Paddle
// collects the customer details at checkout.
type PaddleSubscriptionCheckoutInput struct {
	PriceID     string
	CheckoutURL string
	Metadata    map[string]string
}

// PaddleSubscriptionTransaction is the current state of one checkout or
// renewal. SubscriptionID and CustomerID are empty before Paddle assigns them.
// The period is zero when Paddle reports none. Amounts use the currency's
// lowest unit. CapturedAmount is the sum of the captured payments.
type PaddleSubscriptionTransaction struct {
	ID             string
	Status         string
	CheckoutURL    string
	SubscriptionID string
	CustomerID     string
	CurrencyCode   string
	GrandTotal     int64
	CapturedAmount int64
	CreatedAt      time.Time
	PeriodStart    time.Time
	PeriodEnd      time.Time
	Items          []PaddleSubscriptionTransactionItem
}

// PaddleSubscriptionTransactionItem is one billed price.
type PaddleSubscriptionTransactionItem struct {
	PriceID  string
	Quantity int64
}

// PaddlePaidTransaction is the evidence for one paid subscription period.
// Adjustments retains every refund, credit, and chargeback record.
type PaddlePaidTransaction struct {
	PaddleSubscriptionTransaction
	Adjustments []PaddleAdjustment
}

// PaddleSubscription is the current provider state of one subscription.
type PaddleSubscription struct {
	ID         string
	CustomerID string
	Status     string
	StartedAt  time.Time
}

type paddleSubscriptionPeriodResponse struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

type paddleSubscriptionTransactionResponse struct {
	ID             string                            `json:"id"`
	Status         string                            `json:"status"`
	Origin         string                            `json:"origin"`
	SubscriptionID string                            `json:"subscription_id"`
	CustomerID     string                            `json:"customer_id"`
	CurrencyCode   string                            `json:"currency_code"`
	CreatedAt      time.Time                         `json:"created_at"`
	BillingPeriod  *paddleSubscriptionPeriodResponse `json:"billing_period"`
	Checkout       *PaddleTransactionCheckout        `json:"checkout"`
	Items          []struct {
		Quantity int64 `json:"quantity"`
		Price    struct {
			ID string `json:"id"`
		} `json:"price"`
	} `json:"items"`
	Payments []PaddleTransactionPayment `json:"payments"`
	Details  struct {
		Totals struct {
			GrandTotal string `json:"grand_total"`
		} `json:"totals"`
	} `json:"details"`
}

type paddleSubscriptionResponse struct {
	ID         string    `json:"id"`
	CustomerID string    `json:"customer_id"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
}

type paddleDataResponse[Data any] struct {
	Data Data `json:"data"`
}

// NewPaddleSubscriptionClient selects the "sandbox" or "production"
// environment and rejects a key that identifies the other one. An empty baseURL
// uses the Paddle API. A nil httpClient uses the shared direct HTTP transport.
func NewPaddleSubscriptionClient(environment, apiKey, baseURL string, httpClient *http.Client) (*PaddleSubscriptionClient, error) {
	normalizedEnvironment := strings.ToLower(strings.TrimSpace(environment))
	if _, known := paddleKeyPrefixesByEnvironment[normalizedEnvironment]; !known {
		return nil, fmt.Errorf("%w: %q", ErrPaddleAPIEnvironmentInvalid, environment)
	}
	api, err := newPaddleAPIClient(normalizedEnvironment, apiKey, baseURL, httpClient)
	if err != nil {
		return nil, fmt.Errorf("create Paddle subscription client: %w", err)
	}
	for keyEnvironment, prefix := range paddleKeyPrefixesByEnvironment {
		if keyEnvironment != normalizedEnvironment && strings.HasPrefix(api.apiKey, prefix) {
			return nil, ErrPaddleAPIKeyEnvironmentMismatch
		}
	}
	api.userAgent = paddleSubscriptionUserAgent
	return &PaddleSubscriptionClient{api: api}, nil
}

// CreateCheckout creates one unpaid subscription transaction. Paddle has no
// idempotency key, and the client does not repeat an uncertain creation. A lost
// response can leave an unpaid transaction that no customer received.
func (client *PaddleSubscriptionClient) CreateCheckout(ctx context.Context, input PaddleSubscriptionCheckoutInput) (PaddleSubscriptionTransaction, error) {
	priceID := strings.TrimSpace(input.PriceID)
	if priceID == "" {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: price is required", ErrPaddleSubscriptionCheckoutInvalid)
	}
	if !isPaddleCheckoutURL(input.CheckoutURL) {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: %w", ErrPaddleSubscriptionCheckoutInvalid, ErrPaddleAPICheckoutURLInvalid)
	}
	request := paddleCreateTransactionRequest{
		Items:          []paddleCreateTransactionItem{{PriceID: priceID, Quantity: 1}},
		CollectionMode: paddleCollectionModeAutomatic,
		CustomData:     input.Metadata,
		Checkout:       &PaddleTransactionCheckout{URL: input.CheckoutURL},
	}
	response := paddleDataResponse[paddleSubscriptionTransactionResponse]{}
	if err := client.api.doJSONRequest(ctx, http.MethodPost, paddleTransactionsEndpointPath, request, &response); err != nil {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("create Paddle checkout: %w", err)
	}
	transaction, err := paddleSubscriptionTransaction(response.Data)
	if err != nil {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("create Paddle checkout: %w", err)
	}
	return transaction, nil
}

// GetTransaction reads the current state of one checkout or renewal.
func (client *PaddleSubscriptionClient) GetTransaction(ctx context.Context, transactionID string) (PaddleSubscriptionTransaction, error) {
	transactionID = strings.TrimSpace(transactionID)
	if transactionID == "" {
		return PaddleSubscriptionTransaction{}, ErrPaddleAPITransactionNotFound
	}
	response := paddleDataResponse[paddleSubscriptionTransactionResponse]{}
	path := paddleTransactionsEndpointPath + "/" + url.PathEscape(transactionID)
	if err := client.api.doJSONRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("read Paddle transaction %s: %w", transactionID, err)
	}
	if response.Data.ID != transactionID {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: transaction %s", ErrPaddleAPIResponseInvalid, transactionID)
	}
	return paddleSubscriptionTransaction(response.Data)
}

// GetSubscription reads the current state of one subscription.
func (client *PaddleSubscriptionClient) GetSubscription(ctx context.Context, subscriptionID string) (PaddleSubscription, error) {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return PaddleSubscription{}, ErrPaddleAPISubscriptionNotFound
	}
	response := paddleDataResponse[paddleSubscriptionResponse]{}
	path := paddleSubscriptionsEndpointPath + "/" + url.PathEscape(subscriptionID)
	if err := client.api.doJSONRequest(ctx, http.MethodGet, path, nil, &response); err != nil {
		return PaddleSubscription{}, fmt.Errorf("read Paddle subscription %s: %w", subscriptionID, err)
	}
	if response.Data.ID != subscriptionID {
		return PaddleSubscription{}, fmt.Errorf("%w: subscription %s", ErrPaddleAPIResponseInvalid, subscriptionID)
	}
	return PaddleSubscription(response.Data), nil
}

// GetLatestPaidTransaction reads the newest completed transaction whose billing
// period includes coveredAt, with its adjustments. Both period bounds are
// inclusive. It skips the transaction that records a payment method change,
// because that transaction pays for no period. ErrPaddleAPIPaidTransactionNotFound reports that no completed
// transaction covers coveredAt. A transaction whose captured payments do not
// cover its total is rejected.
func (client *PaddleSubscriptionClient) GetLatestPaidTransaction(ctx context.Context, subscriptionID string, coveredAt time.Time) (PaddlePaidTransaction, error) {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return PaddlePaidTransaction{}, ErrPaddleAPISubscriptionNotFound
	}
	query := url.Values{
		"subscription_id": {subscriptionID}, "status": {paddleTransactionStatusCompleted},
		"order_by": {paddleNewestTransactionsFirst}, "per_page": {paddleTransactionPageSize},
	}
	path := paddleTransactionsEndpointPath + "?" + query.Encode()
	responses, err := listPaddleResources[paddleSubscriptionTransactionResponse](ctx, client.api, path)
	if err != nil {
		return PaddlePaidTransaction{}, fmt.Errorf("list paid Paddle transactions for %s: %w", subscriptionID, err)
	}
	for _, response := range responses {
		if response.SubscriptionID != subscriptionID || response.Status != paddleTransactionStatusCompleted {
			return PaddlePaidTransaction{}, fmt.Errorf("%w: paid transaction for %s", ErrPaddleAPIResponseInvalid, subscriptionID)
		}
		if response.Origin == paddlePaymentMethodChangeOrigin {
			continue
		}
		if period := response.BillingPeriod; period == nil || coveredAt.Before(period.StartsAt) || coveredAt.After(period.EndsAt) {
			continue
		}
		return client.paidTransaction(ctx, response)
	}
	return PaddlePaidTransaction{}, fmt.Errorf("%w: subscription %s", ErrPaddleAPIPaidTransactionNotFound, subscriptionID)
}

func (client *PaddleSubscriptionClient) paidTransaction(ctx context.Context, response paddleSubscriptionTransactionResponse) (PaddlePaidTransaction, error) {
	transaction, err := paddleSubscriptionTransaction(response)
	if err != nil {
		return PaddlePaidTransaction{}, err
	}
	if transaction.CapturedAmount < transaction.GrandTotal {
		return PaddlePaidTransaction{}, fmt.Errorf("%w: transaction %s has %d of %d captured", ErrPaddleAPIResponseInvalid, transaction.ID, transaction.CapturedAmount, transaction.GrandTotal)
	}
	adjustments, err := client.api.ListTransactionAdjustments(ctx, transaction.ID)
	if err != nil {
		return PaddlePaidTransaction{}, err
	}
	return PaddlePaidTransaction{PaddleSubscriptionTransaction: transaction, Adjustments: adjustments}, nil
}

func paddleSubscriptionTransaction(response paddleSubscriptionTransactionResponse) (PaddleSubscriptionTransaction, error) {
	if response.ID == "" || response.Status == "" {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: transaction %q", ErrPaddleAPIResponseInvalid, response.ID)
	}
	grandTotal, err := strconv.ParseInt(response.Details.Totals.GrandTotal, 10, 64)
	if err != nil {
		return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: total for transaction %s", ErrPaddleAPIResponseInvalid, response.ID)
	}
	transaction := PaddleSubscriptionTransaction{
		ID: response.ID, Status: response.Status, SubscriptionID: response.SubscriptionID, CustomerID: response.CustomerID,
		CurrencyCode: response.CurrencyCode, GrandTotal: grandTotal, CreatedAt: response.CreatedAt,
	}
	if response.Checkout != nil {
		transaction.CheckoutURL = response.Checkout.URL
	}
	if response.BillingPeriod != nil {
		transaction.PeriodStart, transaction.PeriodEnd = response.BillingPeriod.StartsAt, response.BillingPeriod.EndsAt
	}
	for _, item := range response.Items {
		transaction.Items = append(transaction.Items, PaddleSubscriptionTransactionItem{PriceID: item.Price.ID, Quantity: item.Quantity})
	}
	for _, payment := range response.Payments {
		if payment.Status != paddlePaymentStatusCaptured {
			continue
		}
		amount, err := strconv.ParseInt(payment.Amount, 10, 64)
		if err != nil || amount < 0 {
			return PaddleSubscriptionTransaction{}, fmt.Errorf("%w: payment for transaction %s", ErrPaddleAPIResponseInvalid, response.ID)
		}
		transaction.CapturedAmount += amount
	}
	return transaction, nil
}
