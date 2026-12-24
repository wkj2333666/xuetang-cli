package auth

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/emmansun/gmsm/sm2"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func keyPair(t *testing.T) (*sm2.PrivateKey, string) {
	t.Helper()
	priv, err := sm2.GenerateKey(rand.Reader)
	must(t, err)
	return priv, "04" + hex.EncodeToString(priv.X.FillBytes(make([]byte, 32))) + hex.EncodeToString(priv.Y.FillBytes(make([]byte, 32)))
}

func TestEncryptPassword(t *testing.T) {
	priv, key := keyPair(t)
	const password = " example-password "
	s, err := EncryptPassword(password, " \n"+key+" ")
	must(t, err)
	b, err := hex.DecodeString(s)
	must(t, err)
	if s != strings.ToLower(s) || len(b) != 65+32+len(password) || b[0] != 4 {
		t.Fatal("unexpected ciphertext encoding")
	}
	_, err = sm2.ParseUncompressedPublicKey(b[:65])
	must(t, err)
	plain, err := priv.Decrypt(rand.Reader, b, sm2.NewPlainDecrypterOpts(sm2.C1C3C2))
	must(t, err)
	if string(plain) != password {
		t.Fatal("incorrect password round trip")
	}
	for _, bad := range []string{"invalid", "04"} {
		if _, err = EncryptPassword(password, bad); err == nil {
			t.Fatal("invalid key accepted")
		}
	}
}

const testSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestGenerateTOTP(t *testing.T) {
	// The low six digits of the SHA-1 vectors from RFC 6238 Appendix B.
	for sec, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		got, err := GenerateTOTP("gezdgnbv-gy3tqojq gezdgnbvgy3tqojq", time.Unix(sec, 0))
		must(t, err)
		if got != want {
			t.Errorf("%d: got %s want %s", sec, got, want)
		}
	}
	a, err := GenerateTOTP("MY", time.Unix(59, 0))
	must(t, err)
	b, err := GenerateTOTP("MY======", time.Unix(59, 0))
	must(t, err)
	if a != b {
		t.Fatal("padding mismatch")
	}
	for _, bad := range []string{"", " - ", "bad!"} {
		if _, err := GenerateTOTP(bad, time.Now()); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
}
