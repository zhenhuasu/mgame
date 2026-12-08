package provider

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zhenhuasu/mgame/pay/model"
)

type appleJWSHeader struct {
	Alg string   `json:"alg"`
	X5c []string `json:"x5c"`
}

type appleNotificationPayload struct {
	NotificationType string `json:"notificationType"`
	Subtype          string `json:"subtype"`
	Data             struct {
		BundleID              string `json:"bundleId"`
		Environment           string `json:"environment"`
		SignedTransactionInfo string `json:"signedTransactionInfo"`
	} `json:"data"`
}

type appleTransactionInfo struct {
	TransactionID         string `json:"transactionId"`
	OriginalTransactionID string `json:"originalTransactionId"`
	ProductID             string `json:"productId"`
	BundleID              string `json:"bundleId"`
	Environment           string `json:"environment"`
	ExpiresDate           int64  `json:"expiresDate"`
}

// VerifyNotification 校验 App Store Server Notification V2 的 JWS 并解析。
func (a *Apple) VerifyNotification(signedPayload string) (*model.AppleNotification, error) {
	payload, err := a.verifyJWS(signedPayload)
	if err != nil {
		return nil, err
	}
	var n appleNotificationPayload
	if err := json.Unmarshal(payload, &n); err != nil {
		return nil, fmt.Errorf("apple notification decode: %w", err)
	}
	if n.NotificationType == "" {
		return nil, fmt.Errorf("%w: missing notificationType", ErrInvalidReceipt)
	}
	out := &model.AppleNotification{
		NotificationType: n.NotificationType,
		Subtype:          n.Subtype,
		Environment:      n.Data.Environment,
	}
	if n.Data.BundleID != "" && a.cfg.BundleID != "" && n.Data.BundleID != a.cfg.BundleID {
		return nil, fmt.Errorf("%w: notification bundle %q", ErrInvalidReceipt, n.Data.BundleID)
	}
	if n.Data.SignedTransactionInfo != "" {
		txPayload, err := decodeJWSPayload(n.Data.SignedTransactionInfo)
		if err != nil {
			return nil, fmt.Errorf("apple transaction decode: %w", err)
		}
		var tx appleTransactionInfo
		if err := json.Unmarshal(txPayload, &tx); err != nil {
			return nil, fmt.Errorf("apple transaction decode: %w", err)
		}
		if tx.BundleID != "" && a.cfg.BundleID != "" && tx.BundleID != a.cfg.BundleID {
			return nil, fmt.Errorf("%w: transaction bundle %q", ErrInvalidReceipt, tx.BundleID)
		}
		out.TransactionID = tx.TransactionID
		out.OriginalID = tx.OriginalTransactionID
		out.ProductID = tx.ProductID
		if out.Environment == "" {
			out.Environment = tx.Environment
		}
	}
	if out.Environment == "Sandbox" && !a.cfg.AllowSandbox && a.cfg.Environment != "sandbox" {
		return nil, fmt.Errorf("%w: sandbox notification", ErrInvalidReceipt)
	}
	return out, nil
}

func (a *Apple) rootPool() (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if a.cfg.RootCertFile != "" {
		data, err := os.ReadFile(a.cfg.RootCertFile)
		if err != nil {
			return nil, fmt.Errorf("read apple root cert: %w", err)
		}
		if !pool.AppendCertsFromPEM(data) {
			// 也支持 DER 证书。
			block, _ := pem.Decode(data)
			if block == nil {
				block = &pem.Block{Type: "CERTIFICATE", Bytes: data}
			}
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return nil, fmt.Errorf("parse apple root cert: %w", err)
			}
			pool.AddCert(cert)
		}
	}
	return pool, nil
}

func (a *Apple) verifyJWS(signed string) ([]byte, error) {
	hdr, payload, sig, signingInput, err := splitJWS(signed)
	if err != nil {
		return nil, err
	}
	if len(hdr.X5c) == 0 {
		return nil, fmt.Errorf("%w: missing x5c", ErrInvalidReceipt)
	}
	chain := make([]*x509.Certificate, 0, len(hdr.X5c))
	for _, raw := range hdr.X5c {
		der, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("decode x5c: %w", err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("parse x5c: %w", err)
		}
		chain = append(chain, cert)
	}
	roots, err := a.rootPool()
	if err != nil {
		return nil, err
	}
	inter := x509.NewCertPool()
	for _, cert := range chain[1:] {
		inter.AddCert(cert)
	}
	if _, err := chain[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: inter,
		CurrentTime:   time.Now(),
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("apple certificate chain: %w", err)
	}
	if err := verifyJWSSignature(hdr.Alg, chain[0].PublicKey, signingInput, sig); err != nil {
		return nil, err
	}
	return payload, nil
}

func decodeJWSPayload(signed string) ([]byte, error) {
	parts := strings.Split(signed, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: malformed jws", ErrInvalidReceipt)
	}
	return base64.RawURLEncoding.DecodeString(parts[1])
}

func splitJWS(signed string) (appleJWSHeader, []byte, []byte, []byte, error) {
	var hdr appleJWSHeader
	parts := strings.Split(signed, ".")
	if len(parts) != 3 {
		return hdr, nil, nil, nil, fmt.Errorf("%w: malformed jws", ErrInvalidReceipt)
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return hdr, nil, nil, nil, fmt.Errorf("decode jws header: %w", err)
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return hdr, nil, nil, nil, fmt.Errorf("decode jws header: %w", err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return hdr, nil, nil, nil, fmt.Errorf("decode jws payload: %w", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return hdr, nil, nil, nil, fmt.Errorf("decode jws signature: %w", err)
	}
	return hdr, payload, sig, []byte(parts[0] + "." + parts[1]), nil
}

func verifyJWSSignature(alg string, pub any, signingInput, sig []byte) error {
	switch alg {
	case "ES256":
		key, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: jws key is not ecdsa", ErrInvalidReceipt)
		}
		sum := sha256.Sum256(signingInput)
		if !ecdsa.VerifyASN1(key, sum[:], sig) {
			return fmt.Errorf("%w: jws signature", ErrInvalidReceipt)
		}
	case "RS256":
		key, ok := pub.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: jws key is not rsa", ErrInvalidReceipt)
		}
		sum := sha256.Sum256(signingInput)
		if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig); err != nil {
			return fmt.Errorf("%w: jws signature: %v", ErrInvalidReceipt, err)
		}
	default:
		return fmt.Errorf("%w: unsupported jws alg %q", ErrInvalidReceipt, alg)
	}
	return nil
}
