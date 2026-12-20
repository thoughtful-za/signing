package cryptoutil

import "github.com/thoughtful-za/signing/internal/crypto"

func RandomHex(n int) (string, error) { return crypto.RandomHex(n) }
