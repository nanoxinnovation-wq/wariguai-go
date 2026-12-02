// Package wariguai fournit le client officiel Wariguai pour Go (1.20+). Zéro dépendance externe.
// Documentation : https://developpeur.wariguai.com/docs#sdk
//
// Payin (encaissement) :
//
//	client, _ := wariguai.New(os.Getenv("WARIGUAI_SECRET_KEY"))
//	paiement, err := client.CreatePayment(ctx, map[string]any{
//	    "amount": 5000, "reference": "CMD-1001", "return_url": "https://monsite.bf/merci",
//	}, "")
//
// Payout (retrait / versement sortant) :
//
//	retrait, err := client.CreatePayout(ctx, map[string]any{
//	    "channel": "ORANGE_MONEY", "number": "76123456", "amount": 25000, "reference": "VERS-01",
//	}, "")
//
// Webhook :
//
//	evt, err := wariguai.VerifyWebhook(rawBody, r.Header.Get("Wariguai-Signature"), webhookSecret, 300)
package wariguai

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Version        = "1.3.0"
	DefaultBaseURL = "https://api.wariguai.com/api/v1"
)

var keyPattern = regexp.MustCompile(`^sk_(test|live)_[0-9A-Za-z]{32}$`)

// APIError représente une erreur renvoyée par Wariguai.
type APIError struct {
	Status  int
	Code    string
	Message string
	Raw     string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("wariguai (%d %s): %s", e.Status, e.Code, e.Message)
}

// Client appelle l'API REST Wariguai côté serveur.
type Client struct {
	SecretKey  string
	BaseURL    string
	Mode       string
	HTTPClient *http.Client
}

// New crée un client Wariguai à partir d'une clé sk_test_… ou sk_live_….
func New(secretKey string) (*Client, error) {
	if !keyPattern.MatchString(secretKey) {
		return nil, errors.New("clé secrète Wariguai invalide : utilise sk_test_… ou sk_live_…")
	}
	mode := "test"
	if strings.HasPrefix(secretKey, "sk_live_") {
		mode = "live"
	}
	return &Client{
		SecretKey:  secretKey,
		BaseURL:    DefaultBaseURL,
		Mode:       mode,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
	}, nil
}

// ───── Payin (Paiements entrants) ─────

func (c *Client) CreatePayment(ctx context.Context, params map[string]any, idempotencyKey string) (map[string]any, error) {
	return c.Request(ctx, http.MethodPost, "/payments", params, idempotencyKey)
}

func (c *Client) GetPayment(ctx context.Context, paymentID string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/payments/"+url.PathEscape(paymentID), nil, "")
}

func (c *Client) ListPayments(ctx context.Context, query map[string]string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/payments"+encodeQuery(query), nil, "")
}

func (c *Client) CancelPayment(ctx context.Context, paymentID string) (map[string]any, error) {
	return c.Request(ctx, http.MethodPost, "/payments/"+url.PathEscape(paymentID)+"/cancel", nil, "")
}

func (c *Client) SimulatePayment(ctx context.Context, paymentID, outcome string) (map[string]any, error) {
	if outcome == "" {
		outcome = "succeeded"
	}
	return c.Request(ctx, http.MethodPost, "/payments/"+url.PathEscape(paymentID)+"/simulate", map[string]any{"outcome": outcome}, "")
}

func (c *Client) IsPaid(ctx context.Context, paymentID string) (bool, error) {
	p, err := c.GetPayment(ctx, paymentID)
	if err != nil {
		return false, err
	}
	status, _ := p["status"].(string)
	return status == "succeeded", nil
}

// ───── Payout (Retraits / Versements sortants) ─────

func (c *Client) CreatePayout(ctx context.Context, params map[string]any, idempotencyKey string) (map[string]any, error) {
	return c.Request(ctx, http.MethodPost, "/payouts", params, idempotencyKey)
}

func (c *Client) GetPayout(ctx context.Context, payoutID string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/payouts/"+url.PathEscape(payoutID), nil, "")
}

func (c *Client) ListPayouts(ctx context.Context, query map[string]string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/payouts"+encodeQuery(query), nil, "")
}

// ───── Liens de paiement ─────

func (c *Client) CreateLink(ctx context.Context, params map[string]any) (map[string]any, error) {
	return c.Request(ctx, http.MethodPost, "/links", params, "")
}

func (c *Client) GetLink(ctx context.Context, linkID string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/links/"+url.PathEscape(linkID), nil, "")
}

func (c *Client) ListLinks(ctx context.Context, query map[string]string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/links"+encodeQuery(query), nil, "")
}

// ───── API SMS (numéro au format international +indicatif obligatoire) ─────

func (c *Client) SendSMS(ctx context.Context, params map[string]any, idempotencyKey string) (map[string]any, error) {
	return c.Request(ctx, http.MethodPost, "/sms", params, idempotencyKey)
}

func (c *Client) GetSMS(ctx context.Context, smsID string) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/sms/"+url.PathEscape(smsID), nil, "")
}

func (c *Client) GetSMSBalance(ctx context.Context) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/sms/balance", nil, "")
}

// ───── Solde & Moyens de paiement ─────

func (c *Client) GetBalance(ctx context.Context) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/balance", nil, "")
}

func (c *Client) GetChannels(ctx context.Context) (map[string]any, error) {
	return c.Request(ctx, http.MethodGet, "/channels", nil, "")
}

// Request exécute une requête HTTP vers l'API Wariguai avec idempotence et 1 nouvel essai sur 5xx/réseau.
func (c *Client) Request(ctx context.Context, method, path string, body any, idempotencyKey string) (map[string]any, error) {
	var rawBody []byte
	if method == http.MethodPost {
		if body == nil {
			rawBody = []byte("{}")
		} else {
			var err error
			rawBody, err = json.Marshal(body)
			if err != nil {
				return nil, err
			}
		}
		if idempotencyKey == "" {
			idempotencyKey = randomHex(16)
		}
	}

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = DefaultBaseURL
	}

	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		var reader io.Reader
		if method == http.MethodPost {
			reader = bytes.NewReader(rawBody)
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.SecretKey)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "wariguai-go/"+Version)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}

		res, err := httpClient.Do(req)
		if err != nil {
			lastErr = &APIError{Code: "network_error", Message: "Wariguai injoignable : " + err.Error()}
			if attempt < 2 {
				time.Sleep(800 * time.Millisecond)
			}
			continue
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()

		var parsed map[string]any
		_ = json.Unmarshal(data, &parsed)
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			if parsed == nil {
				parsed = map[string]any{}
			}
			return parsed, nil
		}

		apiErr := &APIError{Status: res.StatusCode, Code: "api_error", Message: fmt.Sprintf("Erreur Wariguai %d", res.StatusCode), Raw: string(data)}
		if errObj, ok := parsed["error"].(map[string]any); ok {
			if m, ok := errObj["message"].(string); ok && m != "" {
				apiErr.Message = m
			}
			if cd, ok := errObj["code"].(string); ok && cd != "" {
				apiErr.Code = cd
			}
		}
		lastErr = apiErr
		if res.StatusCode < 500 || attempt == 2 {
			return nil, apiErr
		}
		time.Sleep(800 * time.Millisecond)
	}
	return nil, lastErr
}

// VerifyWebhook contrôle la signature HMAC-SHA256 et renvoie l'événement JSON décodé.
func VerifyWebhook(rawPayload []byte, signatureHeader, secret string, toleranceSeconds int64) (map[string]any, error) {
	if secret == "" {
		return nil, &APIError{Code: "missing_secret", Message: "Secret du webhook manquant (whsec_…)"}
	}
	if toleranceSeconds <= 0 {
		toleranceSeconds = 300
	}
	parts := map[string]string{}
	for _, item := range strings.Split(signatureHeader, ",") {
		if k, v, ok := strings.Cut(item, "="); ok {
			parts[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	ts, err := strconv.ParseInt(parts["t"], 10, 64)
	given := parts["v1"]
	if err != nil || ts == 0 || given == "" {
		return nil, &APIError{Status: 400, Code: "invalid_signature", Message: "En-tête Wariguai-Signature absent ou mal formé"}
	}
	if math.Abs(float64(time.Now().Unix()-ts)) > float64(toleranceSeconds) {
		return nil, &APIError{Status: 400, Code: "timestamp_too_old", Message: "Webhook trop ancien (horodatage dépassé)"}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.%s", ts, string(rawPayload))))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(given)) {
		return nil, &APIError{Status: 400, Code: "invalid_signature", Message: "Signature du webhook invalide"}
	}
	var evt map[string]any
	if err := json.Unmarshal(rawPayload, &evt); err != nil {
		return nil, &APIError{Status: 400, Code: "invalid_payload", Message: "Corps JSON invalide"}
	}
	return evt, nil
}

func encodeQuery(query map[string]string) string {
	if len(query) == 0 {
		return ""
	}
	v := url.Values{}
	for k, val := range query {
		if val != "" {
			v.Set(k, val)
		}
	}
	s := v.Encode()
	if s == "" {
		return ""
	}
	return "?" + s
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
