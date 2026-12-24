# Billing: Stripe and Paddle Payments

[Package catalog](../README.md#find-a-library)

Import: `github.com/tyemirov/utils/billing`

Use `billing` for subscriptions, one-time credit packs, customer portals, and
provider webhooks. The package supplies Stripe and Paddle providers, a shared
service, webhook processors, and a GORM subscription repository.

## Start

The executable [service and webhook examples](examples_test.go) show the public API.
Run them from the repository root:

```sh
make test-unit UNIT_PACKAGES='./billing -run Example -v'
```

`ExampleService` reads subscription state and creates a checkout session.
`ExampleWebhookHandler` sends a local HTTP webhook through the handler.
The examples use local provider implementations and need no provider credentials.

## Connect an Application

1. Define plans and packs with `PlanCatalogItem` and `PackCatalogItem`.
2. Construct `NewStripeProvider` or `NewPaddleProvider` with the provider settings and required dependencies.
3. Call `Migrate` for the subscription schema and construct `NewSubscriptionStateRepository`.
4. Construct `NewSubscriptionStatusWebhookProcessor` to apply subscription events.
5. If events grant application credits, add `NewCreditsWebhookProcessor` with the application credit adapter.
6. Combine processors with `NewWebhookProcessorChain` and expose `NewWebhookHandler` through the application router.
7. Construct `NewService` for summaries, checkout, customer portals, synchronization, and checkout reconciliation.

The application controls authentication, route payloads, the checkout interface,
and its credit ledger. Provider credentials, price identifiers, webhook secrets,
and a database connection come from application configuration.

## Public API

| Task | Entry point |
| --- | --- |
| Create and verify application-owned Paddle orders | `NewPaddleCommerceClient` |
| Create and verify application-owned Stripe subscriptions | `NewStripeSubscriptionClient` |
| Create and verify application-owned Paddle subscriptions | `NewPaddleSubscriptionClient` |
| Select a provider | `NewStripeProvider`, `NewPaddleProvider` |
| Read subscription state and create checkout sessions | `Service` |
| Verify and process provider events | `NewWebhookHandler`, `WebhookProcessor` |
| Store subscription state | `Migrate`, `NewSubscriptionStateRepository` |
| Combine state and credit processors | `NewWebhookProcessorChain` |

See [package documentation](doc.go) and [provider contracts](provider.go) for the integration boundaries.

## Application-Owned Paddle Orders

Use `NewPaddleCommerceClient(environment, apiKey, baseURL, httpClient)` when the application owns payment orders and financial reconciliation.
The constructor uses the existing Paddle transport and accepts an optional HTTP client.
An empty `baseURL` selects the Paddle endpoint for the configured environment.
A nil HTTP client selects the shared direct transport.

Call `CreateTransaction` with the selected customer, price, and application order metadata.
The shared client sends that metadata as `custom_data` and creates one automatic-collection transaction.

Set optional `PaddleTransactionInput.CheckoutURL` to select a checkout page for one transaction.
The client sends this value as native `checkout.url` and preserves its query text.
Use an HTTPS URL without credentials or a fragment. Paddle must approve the checkout domain for live use.
If the value is empty, the client omits `checkout` and Paddle uses the account default.
This option does not change the shared account default.

Transaction creation does not automatically repeat after a failed HTTP response or connection loss.
The application must retain uncertain outcomes and reconcile them before another creation attempt.

`GetTransaction` and `ListCustomerTransactions` retain currency, line quantities, exact amounts, checkout URLs, invoice numbers, and payment attempts.
Transaction totals and payout totals retain separate currency codes.
Amounts remain strings in the currency's lowest unit. Nullable fees and earnings remain pointers.
Absent financial evidence remains absent. The transport does not calculate customer credits or decide when a payment permits spending.

The [Paddle transaction reference](https://developer.paddle.com/api-reference/transactions/get-transaction/)
defines the financial fields and nullable values.
The [transaction creation reference](https://developer.paddle.com/api-reference/transactions/create-transaction/)
defines `custom_data` and checkout creation.

The [public client tests](paddle_commerce_client_integration_test.go) use a real local HTTP server.
They verify metadata, exact amounts, separate payout currency, null values, and single-attempt creation after uncertain responses.
They do not qualify a live Paddle account.

Call `ListTransactionAdjustments` to read every adjustment for one transaction.
The client uses the Paddle limit of 50 records per page and follows the shared pagination contract.
An empty transaction scope, duplicate adjustment identity, or unrelated transaction record produces an error.
The client returns no partial list after an HTTP or pagination failure.

Adjustment records retain status, action, original item references, exact amounts, retained fees, and signed earnings.
Payout records retain their own currency and the original chargeback fee before currency conversion, when present.
Transaction responses retain `adjusted_totals` separately from original totals.
The application owns refund policy, account holds, compensating entries, and reconciliation decisions.
See [Paddle adjustment lists](https://developer.paddle.com/api-reference/adjustments/list-adjustments/).

The [adjustment client tests](paddle_adjustments_integration_test.go) use real HTTP requests with controlled processor responses.
They verify multiple pages, financial fields, transaction isolation, and incomplete-response rejection.

## Application-Owned Paddle Subscriptions

Use `NewPaddleSubscriptionClient(environment, apiKey, baseURL, httpClient)` when the application owns checkout records and entitlement decisions.
It needs no plan credits, customer email, webhook, or database.
The environment is `sandbox` or `production`. The constructor rejects a key whose prefix identifies the other environment.
Paddle keys created before May 6, 2025 have no prefix, so the constructor cannot check them.

Call `CreateCheckout` with a price and the page that opens Paddle.js. Paddle must approve the page domain for live use.
Paddle collects the customer details at checkout. The returned `CheckoutURL` contains the transaction ID.
Paddle has no idempotency key, and the client does not repeat a failed creation.
A lost response can leave an unpaid transaction that no customer received.

Call `GetTransaction` to read checkout state, and `GetSubscription` for the current subscription status.

Call `GetLatestPaidTransaction` for payment evidence. Pass the time that the payment must cover, usually the current time.
It selects the newest completed transaction whose billing period includes that time, and it reads every adjustment.
It skips the zero-amount transaction that Paddle creates when a customer changes the payment method.
It returns `ErrPaddleAPIPaidTransactionNotFound` when no completed transaction covers that time.
The client rejects evidence from another subscription and a transaction whose captured payments do not cover its total.
The application decides whether a zero amount, refund, credit, or chargeback permits access.

The API key needs write access to transactions. It needs read access to transactions, subscriptions, and adjustments.

The [Paddle subscription client tests](paddle_subscription_client_test.go) use a local HTTP server.
They do not qualify a live Paddle account or the API key permissions.
See [Paddle transactions](https://developer.paddle.com/api-reference/transactions/list-transactions/).

## Application-Owned Stripe Subscriptions

Use `NewStripeSubscriptionClient(environment, apiKey, baseURL, httpClient)` when the application owns checkout records and entitlement decisions.
It needs no plan credits, customer email, webhook, or database.
The environment is `sandbox` or `production`. The constructor rejects a key from the other environment.
An empty `baseURL` selects the Stripe API. A nil HTTP client selects the shared direct transport.
Each request pins `StripeSubscriptionAPIVersion`.

Call `CreateCheckoutSession` to create a hosted checkout, then redirect the customer to its `URL`.
The client sends the metadata to both the session and its subscription.
Set `ManagedPayments` to select Stripe as merchant of record. The Stripe account and product must be eligible.
Creation does not automatically repeat after a failed response or connection loss.
After a connection loss, repeat the call with the same input and `IdempotencyKey` within 24 hours to recover the original session.
An HTTP 409 response means that another request with the same key can still be in progress. Wait, then repeat the call with the same key.
Stripe stores an HTTP 500 response and replays it for the same key. Reconcile the original outcome in Stripe before you use a new key.
See [Stripe server errors](https://docs.stripe.com/error-low-level#server-errors).

Call `GetCheckoutSession` to read completion or expiration, and `ExpireCheckoutSession` to close an open session.
Call `GetSubscription` for the current status.

Call `GetLatestPaidInvoice` for payment evidence. Pass the time that the payment must cover, usually the current time.
It selects the newest paid invoice with a subscription line whose service period includes that time.
It skips an invoice that contains only one-off items, credits, or subscription lines for other periods.
It returns `ErrStripeAPIPaidInvoiceNotFound` when no paid invoice covers that time.
The result contains every billed line with its price and period, settled payments, refunded amounts, and dispute statuses.
Use this invoice for paid access. A subscription period can advance while its renewal remains unpaid.
The client rejects incomplete evidence, evidence from another subscription, and an invoice with any amount paid outside Stripe.
A zero-amount invoice has no payments. The application decides whether a zero amount, refund, or dispute permits access.

A restricted key needs write access to Checkout Sessions.
It needs read access to subscriptions, invoices, payment intents, charges, and disputes.

The [subscription client tests](stripe_subscription_client_test.go) use a local HTTP server.
They do not qualify a live Stripe account or the restricted key permissions.
See [Managed Payments](https://docs.stripe.com/payments/managed-payments) and [paid invoice payments](https://docs.stripe.com/api/invoice-payment/object).

## Consumer Source Example

PoodleScanner imports this package in `internal/billing/service.go`,
`internal/billing/provider_factory.go`, and `internal/handlers/billing.go`.
These source examples were checked on 2026-09-10. They show source usage.
Provider access and deployed behavior need separate verification.

## Validation

```sh
make test-unit UNIT_PACKAGES=./billing
```

The [architecture document](../ARCHITECTURE.md#criteria-for-separate-modules)
records the criteria for an separate billing module.
