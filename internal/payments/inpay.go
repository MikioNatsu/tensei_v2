package payments

// InPay (inpay.uz): Click, Payme, Uzum, Uzcard and Humo through one payment
// page. Ported from tenseigo's billing/inpay.go.
//
// A payment is applied only after InPay's own API reports the order paid: the
// webhook, the status poll and the sweep all re-check with InPay, so a forged
// callback cannot credit anything.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MikioNatsu/tensei_v2/internal/platform/config"
)

// Invoice is a created payment page.
type Invoice struct {
	PayURL string
	ExtID  string // the provider's order id
}

// Provider is a payment provider. Statuses are "paid", "pending", or a final
// failure: "canceled", "expired" or "failed".
type Provider interface {
	Name() string
	CreateInvoice(ctx context.Context, amountSom int64, orderID, returnURL string) (Invoice, error)
	OrderStatus(ctx context.Context, extID string) (status string, payload map[string]any, err error)
}

// InPayConfig holds the merchant credentials (INPAY_* environment variables).
type InPayConfig struct {
	MerchantID    string
	MerchantToken string
	WebhookSecret string
	BaseURL       string // default https://inpay.uz/api/v1
	CallbackURL   string // the webhook URL InPay calls
}

func (c InPayConfig) Configured() bool {
	return strings.TrimSpace(c.MerchantID) != "" && strings.TrimSpace(c.MerchantToken) != ""
}

type InPay struct {
	cfg  InPayConfig
	http *http.Client

	mu       sync.Mutex
	token    string
	tokenExp time.Time
}

// ProviderFromConfig returns InPay when it is configured, else nil interfaces
// (so'm payments off; crystals still buy subscriptions).
func ProviderFromConfig(cfg *config.Config, log *slog.Logger) (Provider, SignatureChecker) {
	if !cfg.InPay.Configured() {
		log.Warn("InPay is not configured; so'm payments are disabled")
		return nil, nil
	}
	p := NewInPay(InPayConfig{
		MerchantID: cfg.InPay.MerchantID, MerchantToken: cfg.InPay.MerchantToken,
		WebhookSecret: cfg.InPay.WebhookSecret, BaseURL: cfg.InPay.BaseURL,
		CallbackURL: cfg.SiteURL + "/api/v1/payments/inpay/webhook",
	})
	return p, p
}

func NewInPay(cfg InPayConfig) *InPay {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://inpay.uz/api/v1"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &InPay{cfg: cfg, http: &http.Client{Timeout: 15 * time.Second}}
}

func (p *InPay) Name() string { return "inpay" }

// ValidSignature checks the X-InPAY-Signature header (hex HMAC-SHA256 of the body).
func (p *InPay) ValidSignature(body []byte, sig string) bool {
	secret := strings.TrimSpace(p.cfg.WebhookSecret)
	if sig == "" || secret == "" {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(strings.ToLower(strings.TrimSpace(sig))))
}

var errInPayAuth = errors.New("inpay: unauthorized")

func (p *InPay) do(ctx context.Context, method, path string, body any, auth bool) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.cfg.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		tok, err := p.bearer(ctx, false)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := p.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("inpay: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == http.StatusUnauthorized {
		return nil, errInPayAuth
	}
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("inpay: HTTP %d: %.200s", res.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("inpay: invalid JSON: %.200s", raw)
	}
	return out, nil
}

// bearer returns the cached 24h token, refreshing it after 22h or on demand.
func (p *InPay) bearer(ctx context.Context, force bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !force && p.token != "" && time.Now().Before(p.tokenExp) {
		return p.token, nil
	}
	q := url.Values{"merchant_id": {p.cfg.MerchantID}, "merchant_token": {p.cfg.MerchantToken}}
	data, err := p.do(ctx, http.MethodGet, "/authorization/?"+q.Encode(), nil, false)
	if err != nil {
		return "", err
	}
	tok := firstStr(data, "token", "bearer_token", "access_token")
	if tok == "" {
		tok = firstStr(sub(data), "token", "bearer_token")
	}
	if tok == "" {
		return "", fmt.Errorf("inpay: authorization failed: %s", firstStr(data, "message", "error"))
	}
	p.token, p.tokenExp = tok, time.Now().Add(22*time.Hour)
	return tok, nil
}

// authed retries once with a fresh token when InPay rejects the cached one.
func (p *InPay) authed(ctx context.Context, method, path string, body any) (map[string]any, error) {
	out, err := p.do(ctx, method, path, body, true)
	if errors.Is(err, errInPayAuth) {
		if _, err := p.bearer(ctx, true); err != nil {
			return nil, err
		}
		out, err = p.do(ctx, method, path, body, true)
	}
	return out, err
}

func (p *InPay) CreateInvoice(ctx context.Context, amount int64, orderID, returnURL string) (Invoice, error) {
	resp, err := p.authed(ctx, http.MethodPost, "/create/", map[string]any{
		"merchant_id": p.cfg.MerchantID, "amount": amount, "currency": "UZS",
		"order_id": orderID, "callback_url": p.cfg.CallbackURL, "return_url": returnURL,
	})
	if err != nil {
		return Invoice{}, err
	}
	d := sub(resp)
	inv := Invoice{PayURL: firstStr(d, "pay_url", "pay_url_link", "payment_url")}
	if inv.PayURL == "" {
		inv.PayURL = firstStr(resp, "pay_url", "pay_url_link", "payment_url")
	}
	if inv.PayURL == "" {
		return Invoice{}, fmt.Errorf("inpay: no payment URL: %s", firstStr(resp, "message", "error"))
	}
	inv.ExtID = firstStr(d, "cardsystem_order_id", "order_id")
	if inv.ExtID == "" {
		inv.ExtID = firstStr(resp, "cardsystem_order_id", "order_id")
	}
	if inv.ExtID == "" {
		inv.ExtID = orderID
	}
	return inv, nil
}

func (p *InPay) OrderStatus(ctx context.Context, extID string) (string, map[string]any, error) {
	resp, err := p.authed(ctx, http.MethodGet, "/transactions/?"+url.Values{"order_id": {extID}}.Encode(), nil)
	if err != nil {
		return "", nil, err
	}
	d := sub(resp)
	if len(d) == 0 {
		d = resp
	}
	return normStatus(d["status"], d["is_paid"]), d, nil
}

// WebhookRefs lists the order ids a webhook body may name, most specific first.
func WebhookRefs(payload map[string]any) []string {
	d := sub(payload)
	var out []string
	for _, v := range []string{
		firstStr(d, "cardsystem_order_id"), firstStr(payload, "cardsystem_order_id"),
		firstStr(d, "order_id"), firstStr(payload, "order_id"),
	} {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func normStatus(status, isPaid any) string {
	if b, ok := isPaid.(bool); ok && b {
		return "paid"
	}
	switch s := strings.ToLower(strings.TrimSpace(fmt.Sprint(status))); s {
	case "paid", "success", "completed", "complete", "1", "true":
		return "paid"
	case "cancelled", "canceled":
		return "canceled"
	case "expired", "failed", "error", "rejected":
		if s == "error" || s == "rejected" {
			return "failed"
		}
		return s
	}
	return "pending"
}

func sub(m map[string]any) map[string]any {
	if d, ok := m["data"].(map[string]any); ok {
		return d
	}
	return map[string]any{}
}

func firstStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		switch v := m[k].(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		}
	}
	return ""
}
