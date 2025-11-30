package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

var apiKey string
var apiSecret string
var webhookToken string

func loadSSMParameter(ctx context.Context, client *ssm.Client, name string) (string, error) {
	log.Printf("Loading SSM parameter: %s", name)
	dec := true
	out, err := client.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           &name,
		WithDecryption: &dec,
	})
	if err != nil {
		log.Printf("Error loading SSM parameter %s: %v", name, err)
		return "", err
	}
	if out.Parameter == nil || out.Parameter.Value == nil {
		log.Printf("SSM parameter %s has no value", name)
		return "", nil
	}
	log.Printf("Loaded SSM parameter %s successfully", name)
	return *out.Parameter.Value, nil
}

// sign creates an HMAC SHA256 signature required by Binance API for signed endpoints.
func sign(query, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(query))
	return hex.EncodeToString(mac.Sum(nil))
}

func doSignedRequest(method, path string, params map[string]string) ([]byte, error) {
	base := os.Getenv("BINANCE_API_BASE")
	// Default to Binance US as requested; override with BINANCE_API_BASE if needed
	if base == "" {
		base = "https://api.binance.us"
	}
	// prepare query/body
	vals := url.Values{}
	for k, v := range params {
		vals.Set(k, v)
	}
	ts := strconv.FormatInt(time.Now().UnixNano()/int64(time.Millisecond), 10)
	vals.Set("timestamp", ts)
	query := vals.Encode()
	sig := sign(query, apiSecret)
	query = query + "&signature=" + sig
	fullUrl := strings.TrimRight(base, "/") + path

	var req *http.Request
	var err error
	if method == "GET" {
		req, err = http.NewRequest(method, fullUrl+"?"+query, nil)
	} else {
		// POST use form body
		req, err = http.NewRequest(method, fullUrl, strings.NewReader(query))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-MBX-APIKEY", apiKey)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return body, fmt.Errorf("binance API error: %s (%d)", string(body), resp.StatusCode)
	}
	return body, nil
}

// placeMarketBuyWithQuote places a MARKET BUY for BTCUSDT using quoteOrderQty (USDT amount)
func placeMarketBuyWithQuote(quote float64, dryRun bool) (map[string]interface{}, error) {
	if dryRun {
		return map[string]interface{}{"simulated": true, "side": "BUY", "quoteOrderQty": quote}, nil
	}
	q := strconv.FormatFloat(quote, 'f', -1, 64)
	params := map[string]string{
		"symbol":        "BTCUSDT",
		"side":          "BUY",
		"type":          "MARKET",
		"quoteOrderQty": q,
	}
	data, err := doSignedRequest("POST", "/api/v3/order", params)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	_ = json.Unmarshal(data, &out)
	return out, nil
}

// placeMarketSellAll sells the provided quantity of BTC (quantity string) as MARKET SELL
func placeMarketSellAll(quantity float64, dryRun bool) (map[string]interface{}, error) {
	if dryRun {
		return map[string]interface{}{"simulated": true, "side": "SELL", "quantity": quantity}, nil
	}
	q := strconv.FormatFloat(quantity, 'f', -1, 64)
	params := map[string]string{
		"symbol":   "BTCUSDT",
		"side":     "SELL",
		"type":     "MARKET",
		"quantity": q,
	}
	data, err := doSignedRequest("POST", "/api/v3/order", params)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	_ = json.Unmarshal(data, &out)
	return out, nil
}

// getAccountBalances calls Binance's GET /api/v3/account and returns a map of
// asset -> free balance. It requires `apiKey` and `apiSecret` to be set.
func getAccountBalances() (map[string]float64, error) {

	log.Printf("Fetching account balances from Binance")

	if apiKey == "" || apiSecret == "" {
		return nil, fmt.Errorf("binance credentials not available")
	}
	data, err := doSignedRequest("GET", "/api/v3/account", map[string]string{})
	if err != nil {
		return nil, err
	}
	var account struct {
		Balances []struct {
			Asset string `json:"asset"`
			Free  string `json:"free"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(data, &account); err != nil {
		return nil, err
	}
	out := make(map[string]float64)
	for _, b := range account.Balances {
		if b.Free == "0" || b.Free == "0.0" || b.Free == "" {
			continue
		}
		f, err := strconv.ParseFloat(b.Free, 64)
		if err != nil {
			continue
		}
		out[b.Asset] = f
	}
	return out, nil
}

func init() {
	// Default SSM parameter names (use these if env vars not set)

	keyName := os.Getenv("BINANCE_API_KEY_SSM")
	secretName := os.Getenv("BINANCE_API_SECRET_SSM")
	webhookTokenName := os.Getenv("WEBHOOK_TOKEN_SSM")

	if keyName == "" || secretName == "" || webhookTokenName == "" {
		log.Printf("warning: one or more SSM parameter names not set in env vars")
		return
	}

	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Printf("warning: failed to load AWS config: %v — will try env vars fallback", err)
	} else {
		ssmClient := ssm.NewFromConfig(cfg)
		k, err := loadSSMParameter(ctx, ssmClient, keyName)
		if err != nil {
			log.Printf("warning: failed to load SSM parameter %s: %v — will try env vars fallback", keyName, err)
		} else {
			log.Printf("SSM parameter %s loaded successfully", keyName)
			apiKey = k
		}
		s, err := loadSSMParameter(ctx, ssmClient, secretName)
		if err != nil {
			log.Printf("warning: failed to load SSM parameter %s: %v — will try env vars fallback", secretName, err)
		} else {
			log.Printf("SSM parameter %s loaded successfully", secretName)
			apiSecret = s
		}
		if apiKey != "" || apiSecret != "" {
			log.Printf("SSM parameters loaded: key from %s, secret from %s", keyName, secretName)
		}

		d, err := loadSSMParameter(ctx, ssmClient, webhookTokenName)
		if err != nil {
			log.Printf("warning: failed to load SSM parameter %s: %v — will try env vars fallback", webhookTokenName, err)
		} else {
			log.Printf("SSM parameter %s loaded successfully", webhookTokenName)
			webhookToken = d
		}
	}

}

func handler(ctx context.Context, req events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {

	providedToken := req.QueryStringParameters["token"]
	log.Printf("Received webhook request with token: %s", providedToken)
	log.Printf("Expected webhook token: %s", webhookToken)

	if providedToken == "" || providedToken != webhookToken {
		log.Printf("Unauthorized access attempt with token: %s", providedToken)
		return events.APIGatewayProxyResponse{
			StatusCode: 401,
			Body:       `{"error":"unauthorized"}`,
			Headers:    map[string]string{"Content-Type": "application/json"},
		}, nil
	}

	// For safety, do not print secrets. We acknowledge whether they are present.
	body := map[string]interface{}{}

	// parse incoming body for signal
	var payload map[string]interface{}
	if req.Body != "" {
		_ = json.Unmarshal([]byte(req.Body), &payload)
	}
	signal := ""
	if s, ok := payload["signal"].(string); ok {
		signal = strings.ToLower(s)
	}

	if apiKey == "" || apiSecret == "" {
		log.Printf("Binance credentials not set; skipping trade execution")
		body["note"] = "binance credentials not set"
	} else {
		balances, err := getAccountBalances()
		if err != nil {
			log.Printf("warning: failed to fetch balances: %v", err)
			body["balances_error"] = err.Error()
			balances = map[string]float64{}
		}
		log.Printf("Account balances: %v", balances)
		usdt := balances["USDT"]
		btc := balances["BTC"]
		body["USDT"] = usdt
		body["BTC"] = btc

		dryRun := os.Getenv("DRY_RUN") == "true"

		switch signal {
		case "buy":
			log.Printf("Received buy signal")
			if usdt <= 0 {
				log.Printf("No USDT available to buy")
				body["order_result"] = "skipped: no USDT available"
			} else {
				log.Printf("Placing market buy for BTC using %.2f USDT", usdt)
				// use available USDT to buy BTC via quoteOrderQty
				res, err := placeMarketBuyWithQuote(usdt, dryRun)
				if err != nil {
					log.Printf("Failed to place market buy order: %v", err)
					body["order_error"] = err.Error()
				} else {
					log.Printf("Market buy order placed successfully: %v", res)
					body["order_result"] = res
				}
			}
		case "sell":
			log.Printf("Received sell signal")
			if btc <= 0 {
				log.Printf("No BTC available to sell")
				body["order_result"] = "skipped: no BTC available"
			} else {
				log.Printf("Placing market sell for all BTC: %.6f", btc)
				res, err := placeMarketSellAll(btc, dryRun)
				if err != nil {
					log.Printf("Failed to place market sell order: %v", err)
					body["order_error"] = err.Error()
				} else {
					log.Printf("Market sell order placed successfully: %v", res)
					body["order_result"] = res
				}
			}
		default:
			log.Printf("No valid trade signal provided")
			body["note"] = "no trade signal provided"
		}
	}

	resp, err := json.Marshal(body)
	if err != nil {
		return events.APIGatewayProxyResponse{StatusCode: 500, Body: "Internal Server Error"}, nil
	}
	return events.APIGatewayProxyResponse{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(resp),
	}, nil
}

func main() {

	if os.Getenv("LOCAL_INVOKE") == "true" {
		fmt.Println("LOCAL_INVOKE=true — invoking handler directly for local test")
		// Build a minimal API Gateway request from env or defaults
		body := os.Getenv("LOCAL_BODY")
		if body == "" {
			body = "{\"signal\": \"buy\"}" // example
		}
		req := events.APIGatewayProxyRequest{Body: body}
		resp, err := handler(context.Background(), req)
		if err != nil {
			log.Printf("handler error: %v", err)
		}
		log.Printf("handler response: %d %s", resp.StatusCode, resp.Body)
		return
	}

	lambda.Start(handler)
}
