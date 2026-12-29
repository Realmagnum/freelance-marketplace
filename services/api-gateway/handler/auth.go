package handler

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrUnauthorized = errors.New("unauthorized")

type TokenVerifier interface {
	VerifyBearerHeader(authHeader string) (subject string, err error)
}

type HMACTokenVerifier struct {
	secret []byte
	now    func() time.Time
}

func NewHMACTokenVerifier(secret string) *HMACTokenVerifier {
	return &HMACTokenVerifier{
		secret: []byte(secret),
		now:    time.Now,
	}
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ,omitempty"`
}

type jwtClaims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp,omitempty"`
}

func (v *HMACTokenVerifier) VerifyBearerHeader(authHeader string) (string, error) {
	if len(v.secret) == 0 {
		return "", ErrUnauthorized
	}
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return "", ErrUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", ErrUnauthorized
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", ErrUnauthorized
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" {
		return "", ErrUnauthorized
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", ErrUnauthorized
	}

	mac := hmac.New(sha256.New, v.secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(sigBytes, expectedSig) {
		return "", ErrUnauthorized
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrUnauthorized
	}
	var claims jwtClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil || strings.TrimSpace(claims.Sub) == "" {
		return "", ErrUnauthorized
	}
	if claims.Exp > 0 && v.now().Unix() > claims.Exp {
		return "", ErrUnauthorized
	}
	return claims.Sub, nil
}

func SignHS256Token(secret, subject string, exp time.Time) (string, error) {
	if secret == "" || subject == "" {
		return "", fmt.Errorf("secret and subject are required")
	}
	hdrJSON, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", err
	}
	claims := jwtClaims{Sub: subject}
	if !exp.IsZero() {
		claims.Exp = exp.Unix()
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	encodedHdr := base64.RawURLEncoding.EncodeToString(hdrJSON)
	encodedClaims := base64.RawURLEncoding.EncodeToString(claimsJSON)
	signingInput := encodedHdr + "." + encodedClaims

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signingInput))
	encodedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + encodedSig, nil
}
