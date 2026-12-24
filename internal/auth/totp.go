package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// GenerateTOTP computes a six-digit RFC 6238 code with a 30-second period.
func GenerateTOTP(secret string, now time.Time) (string, error) {
	secret = strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, secret)
	enc := base32.StdEncoding
	if !strings.Contains(secret, "=") {
		enc = enc.WithPadding(base32.NoPadding)
	}
	key, err := enc.DecodeString(secret)
	if err != nil || len(key) == 0 {
		return "", errors.New("invalid base32 TOTP secret")
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(now.Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15
	code := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff
	return fmt.Sprintf("%06d", code%1000000), nil
}
