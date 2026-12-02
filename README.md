# wariguai-go

Client officiel **Wariguai** pour **Go 1.20+** (bibliothèque standard uniquement, zéro dépendance externe).  
API officielle : `https://api.wariguai.com/api/v1` · Documentation : https://developpeur.wariguai.com/docs#sdk

## Installation

```bash
go get github.com/nanoxinnovation-wq/wariguai-go@v1.3.0
```

## Exemple rapide (Payin, Payout, SMS & Webhook)

```go
client, _ := wariguai.New(os.Getenv("WARIGUAI_SECRET_KEY"))

// Payin
paiement, err := client.CreatePayment(ctx, map[string]any{
    "amount": 5000, "reference": "CMD-1001", "return_url": "https://maboutique.bf/merci",
}, "")

// Payout
retrait, err := client.CreatePayout(ctx, map[string]any{
    "channel": "ORANGE_MONEY", "number": "76123456", "amount": 25000, "reference": "VERSEMENT-01",
}, "vers-01")

// API SMS (+indicatif obligatoire)
_, err = client.SendSMS(ctx, map[string]any{"to": "+22670123456", "message": "Commande confirmee."}, "")

// Webhook
evt, err := wariguai.VerifyWebhook(rawBody, r.Header.Get("Wariguai-Signature"), webhookSecret, 300)
```
