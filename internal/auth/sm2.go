package auth

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/emmansun/gmsm/sm2"
)

// EncryptPassword returns the ID service's uncompressed C1 || C3 || C2 encoding.
func EncryptPassword(password, publicKeyHex string) (string, error) {
	b, err := hex.DecodeString(strings.TrimSpace(publicKeyHex))
	if err != nil {
		return "", err
	}
	pub, err := sm2.ParseUncompressedPublicKey(b)
	if err != nil {
		return "", err
	}
	ciphertext, err := sm2.Encrypt(rand.Reader, pub, []byte(password), sm2.NewPlainEncrypterOpts(sm2.MarshalUncompressed, sm2.C1C3C2))
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(ciphertext), nil
}
