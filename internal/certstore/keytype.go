package certstore

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
)

const (
	// KeyTypeECDSAP256 identifies ECDSA P-256 leaf private keys (default).
	KeyTypeECDSAP256 = "ecdsa256"
	// KeyTypeECDSAP384 identifies ECDSA P-384 leaf private keys.
	KeyTypeECDSAP384 = "ecdsa384"
	// KeyTypeRSA2048 identifies RSA 2048-bit leaf private keys.
	KeyTypeRSA2048 = "rsa2048"
)

// NormalizeKeyType validates and normalizes a leaf certificate key type string.
func NormalizeKeyType(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", KeyTypeECDSAP256:
		return KeyTypeECDSAP256, nil
	case KeyTypeECDSAP384:
		return KeyTypeECDSAP384, nil
	case KeyTypeRSA2048:
		return KeyTypeRSA2048, nil
	default:
		return "", fmt.Errorf("unsupported certificate key type %q (supported: ecdsa256, ecdsa384, rsa2048)", raw)
	}
}

// DetectCertKeyType inspects an X.509 certificate's public key algorithm and returns its normalized key type.
func DetectCertKeyType(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	switch pub := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		switch pub.Curve {
		case elliptic.P256():
			return KeyTypeECDSAP256
		case elliptic.P384():
			return KeyTypeECDSAP384
		case elliptic.P521():
			return "ecdsa521"
		default:
			return "ecdsa"
		}
	case *rsa.PublicKey:
		if pub.N != nil && pub.N.BitLen() > 0 {
			return fmt.Sprintf("rsa%d", pub.N.BitLen())
		}
		return "rsa"
	default:
		return ""
	}
}

// GenerateLeafKey generates a leaf key pair matching keyType and returns the signer and PEM bytes.
func GenerateLeafKey(keyType string) (crypto.Signer, []byte, error) {
	norm, err := NormalizeKeyType(keyType)
	if err != nil {
		return nil, nil, err
	}
	switch norm {
	case KeyTypeECDSAP256:
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, nil, err
		}
		return key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
	case KeyTypeECDSAP384:
		key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		if err != nil {
			return nil, nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, nil, err
		}
		return key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
	case KeyTypeRSA2048:
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, nil, err
		}
		der := x509.MarshalPKCS1PrivateKey(key)
		return key, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der}), nil
	default:
		return nil, nil, fmt.Errorf("unsupported certificate key type %q", norm)
	}
}
