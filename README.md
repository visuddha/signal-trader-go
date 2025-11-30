# Lambda Binance Trader (Go)

This is a minimal AWS Lambda handler in Go that executes Binance market BUY/SELL orders based on incoming signals.

Features:
- Accepts JSON signals with `signal: "buy"` or `signal: "sell"`.
- `buy` requires `amountUSDT` (how much USDT to spend to buy BTC).
- `sell` will attempt to sell the entire BTC free balance back to USDT.
- Supports `DRY_RUN=true` to simulate orders without touching Binance.
- Records each trade event to `/tmp/trades.jsonl` (newline-delimited JSON).

Environment variables
- `BINANCE_API_KEY` - Binance API key
- `BINANCE_API_SECRET` - Binance API secret
- `DRY_RUN` - set to `true` to skip real trades

Build & test locally

Install dependencies and tidy:

```bash
go mod tidy
```

Build for Lambda (linux):

```bash
GOOS=linux GOARCH=amd64 go build -o main main.go
```

Deploy

This project supports deployment via AWS CDK (preferred). The Lambda execution role must allow network egress to Binance and permission to write to the DynamoDB table.

CDK deploy (standard Go custom runtime)

This repository uses the standard custom runtime approach for Go (`PROVIDED_AL2`). Before deploying with CDK you must build a static Linux `bootstrap` binary that will be packaged and uploaded as the Lambda asset.

1. Install node and AWS CDK v2 (if not installed):

```bash
npm install -g aws-cdk
npm install
```

2. Build the lambda asset (script provided):

```bash
npm run build:lambda
```

This creates `lambda-asset/bootstrap` (statically linked Linux binary). CDK will package that directory as the Lambda asset.

3. Deploy with CDK:

```bash
npx cdk synth
npx cdk deploy --require-approval never
```

CDK will create a DynamoDB table, the Lambda function (PROVIDED_AL2 using your `bootstrap`), and an API Gateway REST API with a POST `/webhook` resource. After deploy, CDK prints the webhook URL.

Testing the webhook (simulate TradingView):

```bash
curl -X POST <WEBHOOK_URL> -H 'Content-Type: application/json' -d '{"signal":"buy","amountUSDT":50}'
```

Replace `<WEBHOOK_URL>` with the `WebhookUrl` output from the CDK deploy. The Lambda expects a JSON body with `signal` set to `buy` or `sell`. For `buy` include `amountUSDT`.

Testing the webhook (simulate TradingView):

```bash
curl -X POST <WEBHOOK_URL> -H 'Content-Type: application/json' -d '{"signal":"buy","amountUSDT":50}'
```

Replace `<WEBHOOK_URL>` with the `WebhookUrl` output from the CDK deploy. The Lambda expects a JSON body with `signal` set to `buy` or `sell`. For `buy` include `amountUSDT`.

Usage

Invoke the Lambda with payloads like:

Buy example:
```json
{ "signal": "buy", "amountUSDT": 50 }
```

Sell example:
```json
{ "signal": "sell" }
```

Safety notes
- This code performs live trades if `DRY_RUN` is not set. Use Binance testnet keys or `DRY_RUN=true` while testing.
- Quantities are sent with limited formatting — you may need to adapt rounding to match Binance lot sizes for production.

CDK deploy

If you prefer AWS CDK instead of SAM, a CDK TypeScript project is included under the repository root. Steps:

1. Install node and AWS CDK v2 (if not installed):

```bash
npm install -g aws-cdk
npm install
```

2. Build the Go binary for Lambda (must be linux binary):

```bash
GOOS=linux GOARCH=amd64 go build -o main main.go
```

3. Deploy with CDK:

```bash
cdk synth
cdk deploy --require-approval never
```

CDK will create a DynamoDB table, the Lambda function (using the `main` binary under the repo), and an API Gateway REST API with a POST `/webhook` resource. After deploy, CDK prints the webhook URL.


npx cdk deploy \
  --parameters BinKeyParamName=/singnal-trader/binance/api-key \
  --parameters BinSecretParamName=/singnal-trader/binance/api-secret \
  --verbose


bash scripts/build_lambda.sh && npx cdk deploy \
  --parameters BinKeyParamName=singnal-trader/binance/api-key \
  --parameters BinSecretParamName=singnal-trader/binance/api-secret \
  --parameters WebhookTokenParamName=singnal-trader/api/api-secret \
  --verbose