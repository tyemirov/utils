package billing_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tyemirov/utils/billing"
)

const (
	paddleSubscriptionTestKey = "pdl_sdbx_apikey_fixture"
	paddleSubscriptionTestID  = "sub_one"
	paddleTransactionListPath = "/transactions"
	paddleAdjustmentListPath  = "/adjustments"
	paddleNoMorePages         = `"meta":{"pagination":{"has_more":false}}`
	paddleDraftFixture        = `{"id":"txn_new","status":"draft","customer_id":null,"subscription_id":null,"currency_code":"USD","created_at":"2026-12-10T10:00:00Z","billing_period":null,
 "checkout":{"url":"https://app.example/checkout/?_ptxn=txn_new"},"items":[{"quantity":1,"price":{"id":"pri_one"}}],"payments":[],"details":{"totals":{"grand_total":"499"}}}`
	paddlePaidFixture = `{"id":"txn_two","status":"completed","customer_id":"ctm_one","subscription_id":"sub_one","currency_code":"USD","created_at":"2026-12-10T10:00:00Z",
 "billing_period":{"starts_at":"2026-12-10T10:00:00Z","ends_at":"2027-01-10T10:00:00Z"},"checkout":null,"items":[{"quantity":1,"price":{"id":"pri_one"}}],
 "payments":[{"payment_attempt_id":"declined","amount":"499","status":"error"},{"payment_attempt_id":"captured","amount":"499","status":"captured"}],"details":{"totals":{"grand_total":"499"}}}`
)

var (
	paddlePeriodStart = time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	paddlePeriodEnd   = time.Date(2027, 1, 10, 10, 0, 0, 0, time.UTC)
	paddleCoveredAt   = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
)

// paddleRoutes maps "METHOD path" to a fixed response body. A later page uses
// "METHOD path?after=cursor".
type paddleRoutes map[string]string

func newPaddleSubscriptionFixture(t *testing.T, routes paddleRoutes, observe func(*http.Request)) *billing.PaddleSubscriptionClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+paddleSubscriptionTestKey {
			t.Error("missing Paddle authentication")
		}
		if request.Header.Get("Paddle-Version") != "1" {
			t.Errorf("Paddle-Version=%q", request.Header.Get("Paddle-Version"))
		}
		if strings.Contains(request.Header.Get("User-Agent"), "PoodleScanner") {
			t.Error("shared client identifies itself as one consumer")
		}
		if observe != nil {
			observe(request)
		}
		route := request.Method + " " + request.URL.Path
		if cursor := request.URL.Query().Get("after"); cursor != "" {
			route += "?after=" + cursor
		}
		body, exists := routes[route]
		if !exists {
			writer.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(writer, `{"error":{"code":"bad_request","detail":"No fixture"}}`)
			return
		}
		_, _ = io.WriteString(writer, body)
	}))
	t.Cleanup(server.Close)
	client, err := billing.NewPaddleSubscriptionClient("sandbox", paddleSubscriptionTestKey, server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func paddleList(records ...string) string {
	return `{"data":[` + strings.Join(records, ",") + `],` + paddleNoMorePages + `}`
}

func validPaddleSubscriptionCheckout() billing.PaddleSubscriptionCheckoutInput {
	return billing.PaddleSubscriptionCheckoutInput{
		PriceID:     "pri_one",
		CheckoutURL: "https://app.example/checkout/",
		Metadata:    map[string]string{"app_user": "user-one"},
	}
}

func TestPaddleSubscriptionClientRequiresKeyForSelectedEnvironment(t *testing.T) {
	for _, scenario := range []struct {
		name, environment, key, baseURL string
		want                            error
	}{
		{"sandbox key", " Sandbox ", " pdl_sdbx_apikey_one ", "", nil},
		{"production key", "production", "pdl_live_apikey_one", "", nil},
		{"key without a prefix", "production", "0123456789", "", nil},
		{"live key in sandbox", "sandbox", "pdl_live_apikey_one", "", billing.ErrPaddleAPIKeyEnvironmentMismatch},
		{"sandbox key in production", "production", "pdl_sdbx_apikey_one", "", billing.ErrPaddleAPIKeyEnvironmentMismatch},
		{"empty key", "sandbox", " ", "", billing.ErrPaddleAPIKeyEmpty},
		{"unknown environment with base URL", "staging", "pdl_sdbx_apikey_one", "https://paddle.example", billing.ErrPaddleAPIEnvironmentInvalid},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			client, err := billing.NewPaddleSubscriptionClient(scenario.environment, scenario.key, scenario.baseURL, nil)
			if !errors.Is(err, scenario.want) || (scenario.want == nil) != (client != nil) {
				t.Fatalf("client=%v error=%v", client, err)
			}
		})
	}
}

func TestPaddleSubscriptionClientCreatesOwnedCheckout(t *testing.T) {
	var body map[string]any
	client := newPaddleSubscriptionFixture(t, paddleRoutes{"POST " + paddleTransactionListPath: `{"data":` + paddleDraftFixture + `}`}, func(request *http.Request) {
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
	})
	transaction, err := client.CreateCheckout(t.Context(), validPaddleSubscriptionCheckout())
	if err != nil {
		t.Fatal(err)
	}
	// An empty customer_id is invalid in Paddle, so the request must omit it.
	wantBody := map[string]any{
		"items":           []any{map[string]any{"price_id": "pri_one", "quantity": float64(1)}},
		"collection_mode": "automatic",
		"custom_data":     map[string]any{"app_user": "user-one"},
		"checkout":        map[string]any{"url": "https://app.example/checkout/"},
	}
	if !reflect.DeepEqual(body, wantBody) {
		t.Fatalf("body=%v", body)
	}
	want := billing.PaddleSubscriptionTransaction{
		ID: "txn_new", Status: billing.PaddleTransactionStatusDraft, CheckoutURL: "https://app.example/checkout/?_ptxn=txn_new",
		CurrencyCode: "USD", GrandTotal: 499, CreatedAt: paddlePeriodStart,
		Items: []billing.PaddleSubscriptionTransactionItem{{PriceID: "pri_one", Quantity: 1}},
	}
	if !reflect.DeepEqual(transaction, want) {
		t.Fatalf("transaction=%+v", transaction)
	}
}

func TestPaddleSubscriptionClientRejectsIncompleteCheckoutBeforeRequest(t *testing.T) {
	var calls atomic.Int64
	client := newPaddleSubscriptionFixture(t, nil, func(*http.Request) { calls.Add(1) })
	for name, change := range map[string]func(*billing.PaddleSubscriptionCheckoutInput){
		"price":        func(input *billing.PaddleSubscriptionCheckoutInput) { input.PriceID = " " },
		"no page":      func(input *billing.PaddleSubscriptionCheckoutInput) { input.CheckoutURL = "" },
		"plain HTTP":   func(input *billing.PaddleSubscriptionCheckoutInput) { input.CheckoutURL = "http://app.example/" },
		"URL fragment": func(input *billing.PaddleSubscriptionCheckoutInput) { input.CheckoutURL += "#pay" },
	} {
		t.Run(name, func(t *testing.T) {
			input := validPaddleSubscriptionCheckout()
			change(&input)
			if _, err := client.CreateCheckout(t.Context(), input); !errors.Is(err, billing.ErrPaddleSubscriptionCheckoutInvalid) {
				t.Fatalf("error=%v", err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("sent %d requests", calls.Load())
	}
}

func TestPaddleSubscriptionClientDoesNotRepeatUncertainCheckoutCreation(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := billing.NewPaddleSubscriptionClient("sandbox", paddleSubscriptionTestKey, server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreateCheckout(t.Context(), validPaddleSubscriptionCheckout()); !errors.Is(err, billing.ErrPaddleAPITransient) || calls.Load() != 1 {
		t.Fatalf("calls=%d error=%v", calls.Load(), err)
	}
}

func TestPaddleSubscriptionClientReadsTransactionState(t *testing.T) {
	client := newPaddleSubscriptionFixture(t, paddleRoutes{
		"GET /transactions/txn_two":   `{"data":` + paddlePaidFixture + `}`,
		"GET /transactions/txn_other": `{"data":` + paddlePaidFixture + `}`,
	}, nil)
	transaction, err := client.GetTransaction(t.Context(), " txn_two ")
	want := billing.PaddleSubscriptionTransaction{
		ID: "txn_two", Status: billing.PaddleTransactionStatusCompleted, SubscriptionID: "sub_one", CustomerID: "ctm_one", CurrencyCode: "USD",
		GrandTotal: 499, CapturedAmount: 499, CreatedAt: paddlePeriodStart, PeriodStart: paddlePeriodStart, PeriodEnd: paddlePeriodEnd,
		Items: []billing.PaddleSubscriptionTransactionItem{{PriceID: "pri_one", Quantity: 1}},
	}
	if err != nil || !reflect.DeepEqual(transaction, want) {
		t.Fatalf("transaction=%+v error=%v", transaction, err)
	}
	for transactionID, wantErr := range map[string]error{
		" ":           billing.ErrPaddleAPITransactionNotFound,
		"txn_other":   billing.ErrPaddleAPIResponseInvalid,
		"txn_missing": billing.ErrPaddleAPIRequestFailed,
	} {
		if _, err = client.GetTransaction(t.Context(), transactionID); !errors.Is(err, wantErr) {
			t.Errorf("%q error=%v", transactionID, err)
		}
	}
}

func TestPaddleSubscriptionClientReadsSubscriptionState(t *testing.T) {
	fixture := `{"data":{"id":"sub_one","customer_id":"ctm_one","status":"active","started_at":"2026-12-10T10:00:00Z","current_billing_period":null}}`
	client := newPaddleSubscriptionFixture(t, paddleRoutes{"GET /subscriptions/sub_one": fixture, "GET /subscriptions/sub_other": fixture}, nil)
	subscription, err := client.GetSubscription(t.Context(), paddleSubscriptionTestID)
	want := billing.PaddleSubscription{ID: "sub_one", CustomerID: "ctm_one", Status: billing.PaddleSubscriptionStatusActive, StartedAt: paddlePeriodStart}
	if err != nil || subscription != want {
		t.Fatalf("subscription=%+v error=%v", subscription, err)
	}
	for subscriptionID, wantErr := range map[string]error{
		"":            billing.ErrPaddleAPISubscriptionNotFound,
		"sub_other":   billing.ErrPaddleAPIResponseInvalid,
		"sub_missing": billing.ErrPaddleAPIRequestFailed,
	} {
		if _, err = client.GetSubscription(t.Context(), subscriptionID); !errors.Is(err, wantErr) {
			t.Errorf("%q error=%v", subscriptionID, err)
		}
	}
}

func TestPaddleSubscriptionClientReadsLatestPaidTransaction(t *testing.T) {
	var transactionQuery, adjustmentQuery url.Values
	client := newPaddleSubscriptionFixture(t, paddleRoutes{
		"GET " + paddleTransactionListPath: paddleList(paddlePaidFixture),
		"GET " + paddleAdjustmentListPath:  paddleList(`{"id":"adj_one","action":"refund","status":"approved","transaction_id":"txn_two"}`),
	}, func(request *http.Request) {
		if request.URL.Path == paddleTransactionListPath {
			transactionQuery = request.URL.Query()
		} else {
			adjustmentQuery = request.URL.Query()
		}
	})
	paid, err := client.GetLatestPaidTransaction(t.Context(), paddleSubscriptionTestID, paddleCoveredAt)
	if err != nil {
		t.Fatal(err)
	}
	wantQuery := url.Values{"subscription_id": {"sub_one"}, "status": {"completed"}, "order_by": {"created_at[DESC]"}, "per_page": {"30"}}
	if !reflect.DeepEqual(transactionQuery, wantQuery) || adjustmentQuery.Get("transaction_id") != "txn_two" {
		t.Errorf("transaction query=%v adjustment query=%v", transactionQuery, adjustmentQuery)
	}
	if paid.ID != "txn_two" || paid.CapturedAmount != 499 || !paid.PeriodEnd.Equal(paddlePeriodEnd) || len(paid.Adjustments) != 1 || paid.Adjustments[0].Action != "refund" {
		t.Fatalf("transaction=%+v", paid)
	}
}

func TestPaddleSubscriptionClientSkipsNewerTransactionWithoutPaymentForPeriod(t *testing.T) {
	for name, newer := range map[string]string{
		"no period":    strings.Replace(paddlePaidFixture, `"billing_period":{"starts_at":"2026-12-10T10:00:00Z","ends_at":"2027-01-10T10:00:00Z"}`, `"billing_period":null`, 1),
		"later period": strings.Replace(paddlePaidFixture, `"starts_at":"2026-12-10T10:00:00Z","ends_at":"2027-01-10T10:00:00Z"`, `"starts_at":"2027-01-10T10:00:00Z","ends_at":"2027-02-10T10:00:00Z"`, 1),
		"changed card": strings.NewReplacer(`"status":"completed"`, `"status":"completed","origin":"subscription_payment_method_change"`, `"499"`, `"0"`).Replace(paddlePaidFixture),
	} {
		newer = strings.Replace(newer, `"id":"txn_two"`, `"id":"txn_new"`, 1)
		for page, routes := range map[string]paddleRoutes{
			"same page": {"GET " + paddleTransactionListPath: paddleList(newer, paddlePaidFixture)},
			"next page": {
				"GET " + paddleTransactionListPath:                    `{"data":[` + newer + `],"meta":{"pagination":{"has_more":true,"next":"https://api.paddle.com/transactions?after=txn_new"}}}`,
				"GET " + paddleTransactionListPath + "?after=txn_new": paddleList(paddlePaidFixture),
			},
		} {
			routes["GET "+paddleAdjustmentListPath] = paddleList()
			t.Run(name+" on "+page, func(t *testing.T) {
				paid, err := newPaddleSubscriptionFixture(t, routes, nil).GetLatestPaidTransaction(t.Context(), paddleSubscriptionTestID, paddleCoveredAt)
				if err != nil || paid.ID != "txn_two" {
					t.Fatalf("transaction=%+v error=%v", paid, err)
				}
			})
		}
	}
}

func TestPaddleSubscriptionClientMatchesPeriodBoundaries(t *testing.T) {
	client := newPaddleSubscriptionFixture(t, paddleRoutes{
		"GET " + paddleTransactionListPath: paddleList(paddlePaidFixture), "GET " + paddleAdjustmentListPath: paddleList(),
	}, nil)
	for name, testCase := range map[string]struct {
		coveredAt time.Time
		want      error
	}{
		"before start": {paddlePeriodStart.Add(-time.Second), billing.ErrPaddleAPIPaidTransactionNotFound},
		"start":        {paddlePeriodStart, nil},
		"end":          {paddlePeriodEnd, nil},
		"after end":    {paddlePeriodEnd.Add(time.Second), billing.ErrPaddleAPIPaidTransactionNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			if paid, err := client.GetLatestPaidTransaction(t.Context(), paddleSubscriptionTestID, testCase.coveredAt); !errors.Is(err, testCase.want) {
				t.Fatalf("transaction=%+v error=%v", paid, err)
			}
		})
	}
}

func TestPaddleSubscriptionClientRejectsIncompletePaymentEvidence(t *testing.T) {
	replace := func(old, replacement string) string {
		changed := strings.Replace(paddlePaidFixture, old, replacement, 1)
		if changed == paddlePaidFixture {
			t.Fatalf("fixture lacks %s", old)
		}
		return changed
	}
	for name, record := range map[string]string{
		"another subscription":   replace(`"subscription_id":"sub_one"`, `"subscription_id":"sub_other"`),
		"unfinished transaction": replace(`"status":"completed"`, `"status":"paid"`),
		"missing transaction ID": replace(`"id":"txn_two"`, `"id":""`),
		"missing total":          replace(`"grand_total":"499"`, `"grand_total":""`),
		"partial capture":        replace(`"grand_total":"499"`, `"grand_total":"999"`),
		"no captured payment":    replace(`"status":"captured"`, `"status":"pending"`),
		"invalid payment amount": replace(`"amount":"499","status":"captured"`, `"amount":"","status":"captured"`),
		"negative payment":       replace(`"amount":"499","status":"captured"`, `"amount":"-1","status":"captured"`),
	} {
		t.Run(name, func(t *testing.T) {
			client := newPaddleSubscriptionFixture(t, paddleRoutes{
				"GET " + paddleTransactionListPath: paddleList(record), "GET " + paddleAdjustmentListPath: paddleList(),
			}, nil)
			if paid, err := client.GetLatestPaidTransaction(t.Context(), paddleSubscriptionTestID, paddleCoveredAt); !errors.Is(err, billing.ErrPaddleAPIResponseInvalid) || paid.ID != "" {
				t.Fatalf("transaction=%+v error=%v", paid, err)
			}
		})
	}
	client := newPaddleSubscriptionFixture(t, paddleRoutes{"POST " + paddleTransactionListPath: `{"data":{}}`}, nil)
	if _, err := client.CreateCheckout(t.Context(), validPaddleSubscriptionCheckout()); !errors.Is(err, billing.ErrPaddleAPIResponseInvalid) {
		t.Errorf("create error=%v", err)
	}
}

func TestPaddleSubscriptionClientReturnsPaymentEvidenceFailures(t *testing.T) {
	for name, routes := range map[string]paddleRoutes{
		"transaction list": {},
		"adjustment list":  {"GET " + paddleTransactionListPath: paddleList(paddlePaidFixture)},
	} {
		t.Run(name, func(t *testing.T) {
			client := newPaddleSubscriptionFixture(t, routes, nil)
			if paid, err := client.GetLatestPaidTransaction(t.Context(), paddleSubscriptionTestID, paddleCoveredAt); !errors.Is(err, billing.ErrPaddleAPIRequestFailed) || paid.ID != "" {
				t.Fatalf("transaction=%+v error=%v", paid, err)
			}
		})
	}
	if _, err := newPaddleSubscriptionFixture(t, nil, nil).GetLatestPaidTransaction(t.Context(), " ", paddleCoveredAt); !errors.Is(err, billing.ErrPaddleAPISubscriptionNotFound) {
		t.Errorf("empty subscription error=%v", err)
	}
}
