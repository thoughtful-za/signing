package config

import (
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	ListenAddr        string
	PublicOrigin      string
	Store             string
	AWSRegion         string
	TableName         string
	DocsBucket        string
	SignupCodeSalt    string
	SignupCodeHash    string
	SessionSecret     string
	OTPPepper         string
	TOTPKey           string
	CookieSecure      bool
	LocalMode         bool
	SESFrom           string
	RespondChannelID  string
	RespondTemplate   string
	RespondToken      string
	HashRequestsURL   string
	HashResponsesURL  string
	SignerMode        string
	RateSignupLimit   int
	RateSignLimit     int
	RateSealLimit     int
	SecurityWhatsApp  bool
	SecurityImageURL  string
	RespondWebhookKey string
	SecurityQueueURL  string
}

func Load() (Config, error) {
	c := Config{
		ListenAddr:        getenv("LISTEN_ADDR", ":8080"),
		PublicOrigin:      getenv("PUBLIC_ORIGIN", "http://localhost:5173"),
		Store:             getenv("STORE", "memory"),
		AWSRegion:         getenv("AWS_REGION", "af-south-1"),
		TableName:         getenv("TABLE_NAME", "signing-main"),
		DocsBucket:        getenv("DOCS_BUCKET", ""),
		SignupCodeSalt:    os.Getenv("SIGNUP_CODE_SALT"),
		SignupCodeHash:    os.Getenv("SIGNUP_CODE_HASH"),
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		OTPPepper:         os.Getenv("OTP_PEPPER"),
		TOTPKey:           os.Getenv("TOTP_KEY"),
		CookieSecure:      getenv("COOKIE_SECURE", "true") != "false",
		LocalMode:         getenv("LOCAL_MODE", "false") == "true",
		SESFrom:           getenv("SES_FROM", "noreply@signing.co.za"),
		RespondChannelID:  getenv("RESPOND_CHANNEL_ID", "590854"),
		RespondTemplate:   getenv("RESPOND_TEMPLATE", "sys_auth_copy"),
		RespondToken:      os.Getenv("RESPOND_API_TOKEN"),
		HashRequestsURL:   os.Getenv("HASH_REQUESTS_QUEUE_URL"),
		HashResponsesURL:  os.Getenv("HASH_RESPONSES_QUEUE_URL"),
		SignerMode:        getenv("SIGNER_MODE", "local"),
		RateSignupLimit:   getenvInt("RATE_SIGNUP_LIMIT", 8),
		RateSignLimit:     getenvInt("RATE_SIGN_LIMIT", 60),
		RateSealLimit:     getenvInt("RATE_SEAL_LIMIT", 30),
		SecurityWhatsApp:  getenv("SECURITY_WHATSAPP", "false") == "true",
		SecurityImageURL:  getenv("SECURITY_ALERT_IMAGE_URL", "https://signing.co.za/whatsapp/security-alert.jpg"),
		RespondWebhookKey: os.Getenv("RESPOND_WEBHOOK_SECRET"),
		SecurityQueueURL:  os.Getenv("SECURITY_CHECK_QUEUE_URL"),
	}
	if c.LocalMode {
		if c.SignupCodeSalt == "" {
			c.SignupCodeSalt = "local-dev-salt"
		}
		if c.SignupCodeHash == "" {
			return c, fmt.Errorf("SIGNUP_CODE_HASH is required")
		}
		if c.SessionSecret == "" {
			c.SessionSecret = "local-dev-session-secret-change-me"
		}
		if c.OTPPepper == "" {
			c.OTPPepper = "local-dev-otp-pepper"
		}
		if c.TOTPKey == "" {
			c.TOTPKey = "local-dev-totp-key-32-bytes-pad!!"
		}
		c.CookieSecure = getenv("COOKIE_SECURE", "false") == "true"
	}
	if c.SignupCodeSalt == "" || c.SignupCodeHash == "" {
		return c, fmt.Errorf("SIGNUP_CODE_SALT and SIGNUP_CODE_HASH are required")
	}
	if c.SessionSecret == "" || c.OTPPepper == "" || c.TOTPKey == "" {
		return c, fmt.Errorf("SESSION_SECRET, OTP_PEPPER and TOTP_KEY are required")
	}
	if _, err := hex.DecodeString(c.SignupCodeHash); err != nil && len(c.SignupCodeHash) != 64 {
		// hash is hex sha256; allow either form
	}
	c.SignupCodeHash = strings.ToLower(c.SignupCodeHash)
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getenvInt(k string, def int) int {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
