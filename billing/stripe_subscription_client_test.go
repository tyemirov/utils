package billing_test

import (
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
	stripeSubscriptionTestKey = "rk_test_fixture"
	stripeSubscriptionTestID  = "sub_one"
	stripeOpenSessionFixture  = `{"id":"cs_test_one","url":"https://checkout.stripe.com/c/pay/cs_test_one","mode":"subscription","status":"open","payment_status":"unpaid","customer":null,"subscription":null,"metadata":{"app_user":"user-one"},"expires_at":1798000000}`
	stripeInvoiceFixture      = `{"id":"in_two","customer":"cus_one","currency":"usd","amount_paid":499,"created":1797000000,
 "parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_one"}},
 "lines":{"has_more":false,"data":[{"id":"il_one","amount":499,"quantity":1,"period":{"start":1797000000,"end":1799678400},"pricing":{"type":"price_details","price_details":{"price":"price_one","product":"prod_one"}}}]},
 "payments":{"has_more":false,"data":[
  {"id":"inpay_canceled","status":"canceled","amount_paid":null,"payment":{"type":"payment_intent","payment_intent":"pi_canceled"}},
  {"id":"inpay_paid","status":"paid","amount_paid":499,"payment":{"type":"payment_intent","payment_intent":"pi_two"}}]}}`
	stripeInvoiceListPath   = "/v1/invoices"
	stripePaymentIntentPath = "/v1/payment_intents/pi_two"
	stripeDisputeListPath   = "/v1/disputes"
)

// stripeRoutes maps "METHOD path" to a fixed response body.
type stripeRoutes map[string]string

func newStripeSubscriptionFixture(t *testing.T, routes stripeRoutes, observe func(*http.Request)) *billing.StripeSubscriptionClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+stripeSubscriptionTestKey {
			t.Error("missing Stripe authentication")
		}
		if request.Header.Get("Stripe-Version") != billing.StripeSubscriptionAPIVersion {
			t.Errorf("Stripe-Version=%q", request.Header.Get("Stripe-Version"))
		}
		if strings.Contains(request.Header.Get("User-Agent"), "PoodleScanner") {
			t.Error("shared client identifies itself as one consumer")
		}
		if observe != nil {
			observe(request)
		}
		body, exists := routes[request.Method+" "+request.URL.Path]
		if !exists {
			writer.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(writer, `{"error":{"code":"resource_missing","message":"No such resource"}}`)
			return
		}
		_, _ = io.WriteString(writer, body)
	}))
	t.Cleanup(server.Close)
	client, err := billing.NewStripeSubscriptionClient("sandbox", stripeSubscriptionTestKey, server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func validStripeSubscriptionCheckout() billing.StripeSubscriptionCheckoutInput {
	return billing.StripeSubscriptionCheckoutInput{
		PriceID:         "price_one",
		SuccessURL:      "https://app.example/checkout/?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:       "https://app.example/checkout/",
		Locale:          "bg",
		Metadata:        map[string]string{"app_user": "user-one"},
		ManagedPayments: true,
		IdempotencyKey:  "intent-one",
	}
}

func TestStripeSubscriptionClientRequiresKeyForSelectedEnvironment(t *testing.T) {
	for _, scenario := range []struct {
		name, environment, key string
		want                   error
	}{
		{"sandbox secret key", "sandbox", "sk_test_one", nil},
		{"sandbox restricted key", " Sandbox ", " rk_test_one ", nil},
		{"production secret key", "production", "sk_live_one", nil},
		{"production restricted key", "production", "rk_live_one", nil},
		{"live key in sandbox", "sandbox", "sk_live_one", billing.ErrStripeAPIKeyEnvironmentMismatch},
		{"test key in production", "production", "rk_test_one", billing.ErrStripeAPIKeyEnvironmentMismatch},
		{"publishable key", "sandbox", "pk_test_one", billing.ErrStripeAPIKeyEnvironmentMismatch},
		{"empty key", "sandbox", " ", billing.ErrStripeAPIKeyEmpty},
		{"unknown environment", "staging", "sk_test_one", billing.ErrStripeAPIEnvironmentInvalid},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			client, err := billing.NewStripeSubscriptionClient(scenario.environment, scenario.key, "", nil)
			if !errors.Is(err, scenario.want) || (scenario.want == nil) != (client != nil) {
				t.Fatalf("client=%v error=%v", client, err)
			}
		})
	}
}

func TestStripeSubscriptionClientCreatesOwnedCheckout(t *testing.T) {
	var form url.Values
	var idempotencyKey string
	client := newStripeSubscriptionFixture(t, stripeRoutes{"POST /v1/checkout/sessions": stripeOpenSessionFixture}, func(request *http.Request) {
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		form = request.PostForm
		idempotencyKey = request.Header.Get("Idempotency-Key")
	})
	session, err := client.CreateCheckoutSession(t.Context(), validStripeSubscriptionCheckout())
	if err != nil {
		t.Fatal(err)
	}
	wantForm := url.Values{
		"mode":                                  {"subscription"},
		"line_items[0][price]":                  {"price_one"},
		"line_items[0][quantity]":               {"1"},
		"success_url":                           {"https://app.example/checkout/?session_id={CHECKOUT_SESSION_ID}"},
		"cancel_url":                            {"https://app.example/checkout/"},
		"locale":                                {"bg"},
		"managed_payments[enabled]":             {"true"},
		"metadata[app_user]":                    {"user-one"},
		"subscription_data[metadata][app_user]": {"user-one"},
	}
	if !reflect.DeepEqual(form, wantForm) || idempotencyKey != "intent-one" {
		t.Fatalf("form=%v key=%q", form, idempotencyKey)
	}
	want := billing.StripeSubscriptionCheckoutSession{
		ID: "cs_test_one", URL: "https://checkout.stripe.com/c/pay/cs_test_one", Status: "open", PaymentStatus: "unpaid",
		Metadata: map[string]string{"app_user": "user-one"}, ExpiresAt: time.Unix(1798000000, 0).UTC(),
	}
	if !reflect.DeepEqual(session, want) {
		t.Fatalf("session=%+v", session)
	}
}

func TestStripeSubscriptionClientOmitsUnselectedCheckoutOptions(t *testing.T) {
	var form url.Values
	client := newStripeSubscriptionFixture(t, stripeRoutes{"POST /v1/checkout/sessions": stripeOpenSessionFixture}, func(request *http.Request) {
		_ = request.ParseForm()
		form = request.PostForm
	})
	input := validStripeSubscriptionCheckout()
	input.Locale, input.ManagedPayments, input.CancelURL = "", false, ""
	if _, err := client.CreateCheckoutSession(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"locale", "managed_payments[enabled]", "cancel_url", "customer"} {
		if form.Has(field) {
			t.Errorf("sent unselected %s", field)
		}
	}
}

func TestStripeSubscriptionClientRejectsIncompleteCheckoutBeforeRequest(t *testing.T) {
	var calls atomic.Int64
	client := newStripeSubscriptionFixture(t, nil, func(*http.Request) { calls.Add(1) })
	for name, change := range map[string]func(*billing.StripeSubscriptionCheckoutInput){
		"price":           func(input *billing.StripeSubscriptionCheckoutInput) { input.PriceID = " " },
		"idempotency key": func(input *billing.StripeSubscriptionCheckoutInput) { input.IdempotencyKey = "" },
		"success URL":     func(input *billing.StripeSubscriptionCheckoutInput) { input.SuccessURL = "/checkout/" },
		"cancel URL":      func(input *billing.StripeSubscriptionCheckoutInput) { input.CancelURL = "ftp://app.example" },
	} {
		t.Run(name, func(t *testing.T) {
			input := validStripeSubscriptionCheckout()
			change(&input)
			if _, err := client.CreateCheckoutSession(t.Context(), input); !errors.Is(err, billing.ErrStripeSubscriptionCheckoutInvalid) {
				t.Fatalf("error=%v", err)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("sent %d requests", calls.Load())
	}
}

func TestStripeSubscriptionClientDoesNotRepeatUncertainCheckoutCreation(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := billing.NewStripeSubscriptionClient("sandbox", stripeSubscriptionTestKey, server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.CreateCheckoutSession(t.Context(), validStripeSubscriptionCheckout()); !errors.Is(err, billing.ErrStripeAPITransient) || calls.Load() != 1 {
		t.Fatalf("calls=%d error=%v", calls.Load(), err)
	}
}

func TestStripeSubscriptionClientReadsAndExpiresCheckout(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET /v1/checkout/sessions/cs_test_done":         `{"id":"cs_test_done","url":null,"mode":"subscription","status":"complete","payment_status":"paid","customer":"cus_one","subscription":"sub_one","metadata":{},"expires_at":1798000000}`,
		"POST /v1/checkout/sessions/cs_test_open/expire": `{"id":"cs_test_open","url":null,"mode":"subscription","status":"expired","payment_status":"unpaid","expires_at":1798000000}`,
	}, nil)
	done, err := client.GetCheckoutSession(t.Context(), "cs_test_done")
	if err != nil || done.Status != billing.StripeCheckoutStatusComplete || done.PaymentStatus != "paid" || done.CustomerID != "cus_one" || done.SubscriptionID != "sub_one" || done.URL != "" {
		t.Fatalf("session=%+v error=%v", done, err)
	}
	expired, err := client.ExpireCheckoutSession(t.Context(), "cs_test_open")
	if err != nil || expired.Status != billing.StripeCheckoutStatusExpired {
		t.Fatalf("session=%+v error=%v", expired, err)
	}
}

func TestStripeSubscriptionClientRejectsUnrelatedCheckoutEvidence(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET /v1/checkout/sessions/cs_other":   stripeOpenSessionFixture,
		"GET /v1/checkout/sessions/cs_payment": `{"id":"cs_payment","mode":"payment","status":"complete"}`,
		"POST /v1/checkout/sessions":           `{"id":"","mode":"subscription"}`,
	}, nil)
	for _, sessionID := range []string{"cs_other", "cs_payment"} {
		if _, err := client.GetCheckoutSession(t.Context(), sessionID); !errors.Is(err, billing.ErrStripeAPIResponseInvalid) {
			t.Errorf("%s error=%v", sessionID, err)
		}
	}
	if _, err := client.CreateCheckoutSession(t.Context(), validStripeSubscriptionCheckout()); !errors.Is(err, billing.ErrStripeAPIResponseInvalid) {
		t.Errorf("create error=%v", err)
	}
	for _, sessionID := range []string{" ", "cs_missing"} {
		if _, err := client.GetCheckoutSession(t.Context(), sessionID); !errors.Is(err, billing.ErrStripeAPICheckoutSessionNotFound) {
			t.Errorf("get %q error=%v", sessionID, err)
		}
		if _, err := client.ExpireCheckoutSession(t.Context(), sessionID); !errors.Is(err, billing.ErrStripeAPICheckoutSessionNotFound) {
			t.Errorf("expire %q error=%v", sessionID, err)
		}
	}
}

func TestStripeSubscriptionClientReadsSubscriptionState(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET /v1/subscriptions/sub_one":   `{"id":"sub_one","customer":"cus_one","status":"active","start_date":1794000000,"cancel_at_period_end":true,"metadata":{"app_user":"user-one"}}`,
		"GET /v1/subscriptions/sub_other": `{"id":"sub_one","customer":"cus_one","status":"active","start_date":1794000000}`,
	}, nil)
	subscription, err := client.GetSubscription(t.Context(), stripeSubscriptionTestID)
	want := billing.StripeSubscription{ID: "sub_one", CustomerID: "cus_one", Status: "active", StartedAt: time.Unix(1794000000, 0).UTC(), CancelAtPeriodEnd: true, Metadata: map[string]string{"app_user": "user-one"}}
	if err != nil || !reflect.DeepEqual(subscription, want) {
		t.Fatalf("subscription=%+v error=%v", subscription, err)
	}
	if _, err = client.GetSubscription(t.Context(), "sub_other"); !errors.Is(err, billing.ErrStripeAPIResponseInvalid) {
		t.Errorf("unrelated subscription error=%v", err)
	}
	for _, subscriptionID := range []string{"", "sub_missing"} {
		if _, err = client.GetSubscription(t.Context(), subscriptionID); !errors.Is(err, billing.ErrStripeAPISubscriptionNotFound) {
			t.Errorf("%q error=%v", subscriptionID, err)
		}
	}
}

func TestStripeSubscriptionClientReadsLatestPaidInvoice(t *testing.T) {
	var invoiceQuery url.Values
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET " + stripeInvoiceListPath:   `{"has_more":true,"data":[` + stripeInvoiceFixture + `]}`,
		"GET " + stripePaymentIntentPath: `{"id":"pi_two","status":"succeeded","latest_charge":{"id":"ch_two","amount_refunded":0,"disputed":false}}`,
	}, func(request *http.Request) {
		if request.URL.Path == stripeInvoiceListPath {
			invoiceQuery = request.URL.Query()
		}
	})
	invoice, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID)
	if err != nil {
		t.Fatal(err)
	}
	if invoiceQuery.Get("subscription") != "sub_one" || invoiceQuery.Get("status") != "paid" || invoiceQuery.Get("limit") != "1" || invoiceQuery.Get("expand[]") != "data.payments" {
		t.Errorf("query=%v", invoiceQuery)
	}
	want := billing.StripePaidInvoice{
		ID: "in_two", SubscriptionID: "sub_one", CustomerID: "cus_one", Currency: "usd", AmountPaid: 499, CreatedAt: time.Unix(1797000000, 0).UTC(),
		Lines:    []billing.StripeInvoiceLine{{PriceID: "price_one", Amount: 499, Quantity: 1, PeriodStart: time.Unix(1797000000, 0).UTC(), PeriodEnd: time.Unix(1799678400, 0).UTC()}},
		Payments: []billing.StripeInvoicePayment{{PaymentIntentID: "pi_two", ChargeID: "ch_two", AmountPaid: 499}},
	}
	if !reflect.DeepEqual(invoice, want) {
		t.Fatalf("invoice=%+v", invoice)
	}
}

func TestStripeSubscriptionClientRetainsRefundAndDisputeEvidence(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
		"GET " + stripePaymentIntentPath: `{"id":"pi_two","status":"succeeded","latest_charge":{"id":"ch_two","amount_refunded":200,"disputed":true}}`,
		"GET " + stripeDisputeListPath:   `{"has_more":false,"data":[{"id":"dp_one","status":"under_review"},{"id":"dp_two","status":"won"}]}`,
	}, func(request *http.Request) {
		if request.URL.Path == stripeDisputeListPath && request.URL.Query().Get("payment_intent") != "pi_two" {
			t.Error("unscoped dispute list")
		}
	})
	invoice, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID)
	if err != nil {
		t.Fatal(err)
	}
	payment := invoice.Payments[0]
	if payment.AmountRefunded != 200 || !reflect.DeepEqual(payment.DisputeStatuses, []string{"under_review", "won"}) {
		t.Fatalf("payment=%+v", payment)
	}
}

func TestStripeSubscriptionClientRetainsZeroAmountInvoiceWithoutPayment(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{
		"GET " + stripeInvoiceListPath: `{"data":[{"id":"in_free","customer":"cus_one","currency":"usd","amount_paid":0,"created":1797000000,"parent":{"subscription_details":{"subscription":"sub_one"}},"lines":{"data":[]},"payments":{"data":[]}}]}`,
	}, nil)
	invoice, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID)
	if err != nil || invoice.AmountPaid != 0 || len(invoice.Payments) != 0 {
		t.Fatalf("invoice=%+v error=%v", invoice, err)
	}
}

func TestStripeSubscriptionClientReportsMissingPaidInvoice(t *testing.T) {
	client := newStripeSubscriptionFixture(t, stripeRoutes{"GET " + stripeInvoiceListPath: `{"data":[]}`}, nil)
	if _, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID); !errors.Is(err, billing.ErrStripeAPIPaidInvoiceNotFound) {
		t.Errorf("unpaid subscription error=%v", err)
	}
	if _, err := client.GetLatestPaidInvoice(t.Context(), " "); !errors.Is(err, billing.ErrStripeAPISubscriptionNotFound) {
		t.Errorf("empty subscription error=%v", err)
	}
}

func TestStripeSubscriptionClientRejectsIncompletePaymentEvidence(t *testing.T) {
	paidIntent := `{"id":"pi_two","status":"succeeded","latest_charge":{"id":"ch_two","amount_refunded":0,"disputed":true}}`
	replace := func(old, replacement string) string {
		changed := strings.Replace(stripeInvoiceFixture, old, replacement, 1)
		if changed == stripeInvoiceFixture {
			t.Fatalf("fixture lacks %s", old)
		}
		return `{"data":[` + changed + `]}`
	}
	for name, routes := range map[string]stripeRoutes{
		"another subscription": {"GET " + stripeInvoiceListPath: replace(`"subscription":"sub_one"`, `"subscription":"sub_other"`)},
		"missing invoice ID":   {"GET " + stripeInvoiceListPath: replace(`"id":"in_two"`, `"id":""`)},
		"truncated lines":      {"GET " + stripeInvoiceListPath: replace(`"lines":{"has_more":false`, `"lines":{"has_more":true`)},
		"truncated payments":   {"GET " + stripeInvoiceListPath: replace(`"payments":{"has_more":false`, `"payments":{"has_more":true`)},
		"unexpanded payments":  {"GET " + stripeInvoiceListPath: replace(`"payments":`, `"other":`)},
		"payment outside Stripe": {"GET " + stripeInvoiceListPath: replace(
			`"payment":{"type":"payment_intent","payment_intent":"pi_two"}`, `"payment":{"type":"payment_record","payment_record":"pr_one"}`)},
		"unsettled payment intent": {
			"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
			"GET " + stripePaymentIntentPath: `{"id":"pi_two","status":"processing","latest_charge":{"id":"ch_two"}}`},
		"missing charge": {
			"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
			"GET " + stripePaymentIntentPath: `{"id":"pi_two","status":"succeeded","latest_charge":null}`},
		"disputed charge without dispute": {
			"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
			"GET " + stripePaymentIntentPath: paidIntent,
			"GET " + stripeDisputeListPath:   `{"data":[]}`},
		"truncated disputes": {
			"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
			"GET " + stripePaymentIntentPath: paidIntent,
			"GET " + stripeDisputeListPath:   `{"has_more":true,"data":[{"id":"dp_one","status":"won"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			client := newStripeSubscriptionFixture(t, routes, nil)
			if invoice, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID); !errors.Is(err, billing.ErrStripeAPIResponseInvalid) || invoice.ID != "" {
				t.Fatalf("invoice=%+v error=%v", invoice, err)
			}
		})
	}
}

func TestStripeSubscriptionClientReturnsProviderFailures(t *testing.T) {
	for name, routes := range map[string]stripeRoutes{
		"invoice list":   {},
		"payment intent": {"GET " + stripeInvoiceListPath: `{"data":[` + stripeInvoiceFixture + `]}`},
		"dispute list": {
			"GET " + stripeInvoiceListPath:   `{"data":[` + stripeInvoiceFixture + `]}`,
			"GET " + stripePaymentIntentPath: `{"id":"pi_two","status":"succeeded","latest_charge":{"id":"ch_two","disputed":true}}`},
	} {
		t.Run(name, func(t *testing.T) {
			client := newStripeSubscriptionFixture(t, routes, nil)
			if invoice, err := client.GetLatestPaidInvoice(t.Context(), stripeSubscriptionTestID); !errors.Is(err, billing.ErrStripeAPIRequestFailed) || invoice.ID != "" {
				t.Fatalf("invoice=%+v error=%v", invoice, err)
			}
		})
	}
}
