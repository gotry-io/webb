package number

import (
	"encoding/json/jsontext"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestNumbers(t *testing.T) {
	for text, want := range map[string]string{
		"1299": "1299", "0": "0", "12.5": "12.5", "12,50": "12.5", "0.299": "0.299", "0,299": "0.299", "1299.00": "1299", "1299.500": "1299.5", "19.9999": "19.9999",
		"$20": "20", "€ 20": "20", "20 USD": "20", "CHF20": "20", "US$20/month": "20", "20 m²": "20", "20kg": "20", "v5": "5", "20€": "20",

		// One dot or comma before three digits groups thousands, and of two kinds the last
		// one begins the decimals.
		"$1,299": "1299", "1.299 €": "1299", "$1,299.00": "1299", "1.299,00 €": "1299", "1,234,567": "1234567", "1.234.567,89": "1234567.89", "1,234,567.5": "1234567.5",
		"₹1,00,000": "100000", "₹12,34,567.50": "1234567.5",
		"1 299,00 €": "1299", "1\u00a0299 kr": "1299", "12\u202f345\u202f678": "12345678", "CHF 1'299.–": "1299", "CHF 1’299.50": "1299.5", "20,– €": "20", "20.-": "20",

		"-5": "-5", "−5 °C": "-5", "-$5": "-5", "$-5": "-5", "(-5)": "-5", "X-5": "5", "up to -20%": "-20",

		// Several are one when they are the same, or when one stands beside a currency.
		"$19.99$19.99": "19.99", "$20 for 12 months": "20", "12 × 20 €": "20", "$1,299.00 (incl. 19% VAT)": "1299", "Was 120, now $90": "90", "iPhone 15: $799": "799", "-20% $80": "80", "1.12.2026: $20": "20",
	} {
		n, err := inText(text)
		if number, _ := new(big.Rat).SetString(want); err != nil || n.Cmp(number) != 0 {
			t.Errorf("%q is %v, %v, want %s", text, n, err, want)
		}
	}
	for text, why := range map[string]string{
		"": "no number", "Contact us": "no number", "Sold out": "no number", "Kontakt: –": "no number",
		"$20 – $30": "several", "20-30": "several", "from 20 to 30": "several", "12:30": "several", "2026-12-01": "several", "20 30": "several", "€20 €30": "several", "1e5": "several", strings.Repeat("1 ", 200): "several",
		"1.12.2026": "no number", "1.2.3": "no number", "1,29,50": "no number", "1.29,50": "no number", "1,299,00": "no number", "1.299,00.50": "no number",
		"1.2k": "shortened", "1.2K stars": "shortened", "$3M": "shortened", "2 million": "shortened", "1,5 Mio. €": "shortened", "3.5 billion": "shortened", "1.2万": "shortened",
		"1½": "no number", "½": "no number", "١٢٣": "no number", "１２３ 4": "no number",
	} {
		if n, err := inText(text); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q is %v, %v, want an error about %q", text, n, err, why)
		}
	}
}

func TestNumbersOfPrograms(t *testing.T) {
	for value, want := range map[string]string{
		`1.299`: "1299/1000", `"1.299"`: "1299/1000", `"1299.00"`: "1299", `-3`: "-3", `1.5e3`: "1500", `1e-2`: "1/100", `"$1.299"`: "1299", `"1.299,00"`: "1299", `0`: "0",
	} {
		if n, err := Of(jsontext.Value(value), true); err != nil || n.RatString() != want {
			t.Errorf("%s is %v, %v, want %s", value, n, err, want)
		}
	}
	if n, err := Of(jsontext.Value(`"1.299"`), false); err != nil || n.RatString() != "1299" {
		t.Errorf("what a page shows is read as a person does: %v, %v", n, err)
	}
	for _, value := range []string{`true`, `["1"]`, `{"a": 1}`, `1e999999999`, `1e-999999999`, `"` + strings.Repeat("9", 5000) + `"`, strings.Repeat("9", 5000)} {
		if n, err := Of(jsontext.Value(value), true); err == nil {
			t.Errorf("%.50s is %v", value, n)
		}
	}
}

func TestLongTexts(t *testing.T) {
	for _, part := range []string{"a", "$", "1 000 ", "111 ", "1,111", "1", "1.", " -"} {
		text := strings.Repeat(part, 500_000/len(part)) + "1"
		start := time.Now()
		inText(text)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("a text of %q takes %v", part, took)
		}
	}
	value := jsontext.Value(`"` + strings.Repeat("no\t number ", 100) + `"`)
	if _, err := Of(value, false); err == nil || len([]rune(err.Error())) > 250 || !strings.HasSuffix(err.Error(), "…”") {
		t.Errorf("a long text is named as %v", err)
	}
}

// What a page says is a stranger's.
func FuzzNumbers(f *testing.F) {
	f.Add("$1,299.00 (−5%)")
	f.Add("1.299,00 €")
	f.Fuzz(func(t *testing.T, text string) {
		value, err := jsontext.AppendQuote(nil, text)
		if err != nil {
			return
		}
		Of(value, false)
		Of(value, true)
	})
}
