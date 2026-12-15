package githubapp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"time"
)

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// AppJWT is a JWT for the App itself (RS256), valid ten minutes (GitHub's limit) and backdated a minute against
// clock drift. The key file is read now and its contents are never part of an error.
func AppJWT(clientID, keyFile string, now time.Time) (string, error) {
	pemBytes, err := os.ReadFile(keyFile)
	if err != nil {
		return "", fmt.Errorf("the App key file cannot be read: %s", keyFile)
	}
	key, err := parseKey(pemBytes)
	if err != nil {
		return "", fmt.Errorf("the App key file %s is not a PEM RSA private key", keyFile)
	}
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	body, _ := json.Marshal(map[string]any{"iat": now.Unix() - 60, "exp": now.Unix() + 540, "iss": clientID})
	input := b64url(head) + "." + b64url(body)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("the App key file %s could not sign", keyFile)
	}
	return input + "." + b64url(sig), nil
}

func parseKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("no PEM block")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("not RSA")
	}
	return key, nil
}
