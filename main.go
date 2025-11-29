package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

const (
	binanceBase = "https://api.binance.com"
	symbol      = "BTCUSDT"
	tradesFile  = "/tmp/trades.jsonl"
)

var (
	apiKey    = os.Getenv("BINANCE_API_KEY")
	apiSecret = os.Getenv("BINANCE_API_SECRET")
	dryRun    = strings.ToLower(os.Getenv("DRY_RUN")) == "true"
	ddbTable  = os.Getenv("DDB_TABLE")
	awsRegion = os.Getenv("AWS_REGION")
	ddbClient *dynamodb.Client
)

type SignalRequest struct {
	Signal     string  `json:"signal"`
	AmountUSDT float64 `json:"amountUSDT,omitempty"` // used for buy: how much USDT to spend
}

type TradeResult struct {
	Timestamp time.Time       `json:"timestamp"`
	Signal    string          `json:"signal"`
	Payload   json.RawMessage `json:"payload"`
	Note      string          `json:"note,omitempty"`
}

func main() {
	if apiKey == "" || apiSecret == "" {
		fmt.Fprintln(os.Stderr, "WARN: BINANCE_API_KEY or BINANCE_API_SECRET not set — use DRY_RUN=true to test without trading")
	}
	initDDB()
	lambda.Start(handler)
}

func initDDB() {
	if ddbTable == "" {
		return
	}
	rand.Seed(time.Now().UnixNano())
	var cfgOpts []func(*config.LoadOptions) error
	if awsRegion != "" {
		cfgOpts = append(cfgOpts, config.WithRegion(awsRegion))
	}
	cfg, err := config.LoadDefaultConfig(context.Background(), cfgOpts...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "WARN: failed to load AWS config for DynamoDB:", err)
		return
	}
	ddbClient = dynamodb.NewFromConfig(cfg)
}

func handler(evt events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	var req SignalRequest
	if err := json.Unmarshal([]byte(evt.Body), &req); err != nil {
		return events.APIGatewayProxyResponse{StatusCode: 400, Body: "invalid request body"}, nil
	}
	req.Signal = strings.ToLower(strings.TrimSpace(req.Signal))
	var res interface{}
	var err error
	switch req.Signal {
	case "buy":
		if req.AmountUSDT <= 0 {
			return events.APIGatewayProxyResponse{StatusCode: 400, Body: "buy signal requires amountUSDT > 0"}, nil
		}
		res, err = handleBuy(req.AmountUSDT)
	case "sell":
		res, err = handleSell()
	default:
		return events.APIGatewayProxyResponse{StatusCode: 400, Body: fmt.Sprintf("unknown signal: %s", req.Signal)}, nil
	}
	if err != nil {
		return events.APIGatewayProxyResponse{StatusCode: 500, Body: err.Error()}, nil
	}
	b, _ := json.Marshal(res)
	return events.APIGatewayProxyResponse{StatusCode: 200, Body: string(b)}, nil
}

func handleBuy(amountUSDT float64) (interface{}, error) {
	note := ""
	if dryRun {
		note = "dry-run: no order submitted"
		payload := map[string]interface{}{"action": "buy", "quoteOrderQty": amountUSDT}
		rec, _ := json.Marshal(payload)
		saveTrade("buy", rec, note)
		return map[string]interface{}{"status": "ok", "note": note, "payload": payload}, nil
	}

	// Create market buy using quoteOrderQty
	params := url.Values{}
	params.Set("symbol", symbol)
	params.Set("side", "BUY")
	params.Set("type", "MARKET")
	// quoteOrderQty instructs Binance to spend this amount of USDT
	params.Set("quoteOrderQty", fmt.Sprintf("%.2f", amountUSDT))

	respBody, err := signedRequest("POST", "/api/v3/order", params)
	if err != nil {
		return nil, err
	}
	saveTrade("buy", respBody, "executed")
	var out map[string]interface{}
	json.Unmarshal(respBody, &out)
	return out, nil
}

func handleSell() (interface{}, error) {
	note := ""
	// Fetch BTC balance
	balances, err := getAccountBalances()
	if err != nil {
		return nil, err
	}
	btcFreeStr := balances["BTC"]
	if btcFreeStr == "" {
		return nil, errors.New("BTC balance not found")
	}
	btcFree, err := strconv.ParseFloat(btcFreeStr, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid BTC balance: %v", err)
	}
	if btcFree <= 0 {
		return nil, errors.New("no BTC available to sell")
	}

	if dryRun {
		note = "dry-run: no order submitted"
		payload := map[string]interface{}{"action": "sell", "quantity": btcFree}
		rec, _ := json.Marshal(payload)
		saveTrade("sell", rec, note)
		return map[string]interface{}{"status": "ok", "note": note, "payload": payload}, nil
	}

	// Create market sell for the whole BTC amount
	params := url.Values{}
	params.Set("symbol", symbol)
	params.Set("side", "SELL")
	params.Set("type", "MARKET")
	// quantity must be BTC amount
	params.Set("quantity", fmt.Sprintf("%.8f", btcFree))

	respBody, err := signedRequest("POST", "/api/v3/order", params)
	if err != nil {
		return nil, err
	}
	saveTrade("sell", respBody, "executed")
	var out map[string]interface{}
	json.Unmarshal(respBody, &out)
	return out, nil
}

// getAccountBalances returns a map asset -> free string value
func getAccountBalances() (map[string]string, error) {
	params := url.Values{}
	respBody, err := signedRequest("GET", "/api/v3/account", params)
	if err != nil {
		return nil, err
	}
	var acct struct {
		Balances []struct {
			Asset string `json:"asset"`
			Free  string `json:"free"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(respBody, &acct); err != nil {
		return nil, err
	}
	m := make(map[string]string)
	for _, b := range acct.Balances {
		m[b.Asset] = b.Free
	}
	return m, nil
}

func signedRequest(method, path string, params url.Values) ([]byte, error) {
	if params == nil {
		params = url.Values{}
	}
	// add timestamp
	ts := time.Now().UnixNano() / int64(time.Millisecond)
	params.Set("timestamp", strconv.FormatInt(ts, 10))
	// small recvWindow to be safe
	if _, ok := params["recvWindow"]; !ok {
		params.Set("recvWindow", "5000")
	}
	qs := params.Encode()
	sig := sign(qs, apiSecret)
	qs = qs + "&signature=" + sig

	fullURL := binanceBase + path
	var req *http.Request
	var err error
	if strings.ToUpper(method) == "GET" {
		req, err = http.NewRequest("GET", fullURL+"?"+qs, nil)
	} else {
		req, err = http.NewRequest(method, fullURL, strings.NewReader(qs))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-MBX-APIKEY", apiKey)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("binance error: %s", string(body))
	}
	return body, nil
}

func sign(data, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func saveTrade(signal string, payload []byte, note string) {
	tr := TradeResult{Timestamp: time.Now().UTC(), Signal: signal, Payload: json.RawMessage(payload), Note: note}

	// If DynamoDB is configured and client available, try to put item there first.
	if ddbClient != nil && ddbTable != "" {
		item := map[string]interface{}{
			"TradeID":   fmt.Sprintf("%d-%d", time.Now().UnixNano(), rand.Int63()),
			"Timestamp": tr.Timestamp.Format(time.RFC3339Nano),
			"Signal":    tr.Signal,
			"Payload":   string(payload),
			"Note":      tr.Note,
		}
		av, err := attributevalue.MarshalMap(item)
		if err == nil {
			_, err = ddbClient.PutItem(context.Background(), &dynamodb.PutItemInput{TableName: &ddbTable, Item: av})
		}
		if err == nil {
			return
		}
		fmt.Fprintln(os.Stderr, "WARN: failed to put item to DynamoDB:", err)
		// fallthrough to local file fallback
	}

	// fallback: write to local /tmp file (useful for Lambda local debugging)
	dir := filepath.Dir(tradesFile)
	os.MkdirAll(dir, 0o755)
	b, _ := json.Marshal(tr)
	// append as newline-delimited JSON
	f, err := os.OpenFile(tradesFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to open trades file:", err)
		return
	}
	defer f.Close()
	f.Write(b)
	f.Write([]byte("\n"))
}
