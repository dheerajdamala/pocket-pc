package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type KeyPair struct {
	DeviceID   string `json:"device_id"`
	PublicKey  string `json:"public_key"`  // base64
	PrivateKey string `json:"private_key"` // base64
	pub        ed25519.PublicKey
	priv       ed25519.PrivateKey
}

// DeriveDeviceID computes Base64URL-no-padding(SHA-256(pubKey)).
func DeriveDeviceID(pubKey ed25519.PublicKey) string {
	sum := sha256.Sum256(pubKey)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// LoadOrCreate loads an Ed25519 keypair from path or creates and persists a new one.
func LoadOrCreate(path string) (*KeyPair, error) {
	if data, err := os.ReadFile(path); err == nil {
		var kp KeyPair
		if err := json.Unmarshal(data, &kp); err != nil {
			return nil, fmt.Errorf("parse identity file: %w", err)
		}
		pubBytes, err := base64.StdEncoding.DecodeString(kp.PublicKey)
		if err != nil || len(pubBytes) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("invalid stored public key")
		}
		privBytes, err := base64.StdEncoding.DecodeString(kp.PrivateKey)
		if err != nil || len(privBytes) != ed25519.PrivateKeySize {
			return nil, fmt.Errorf("invalid stored private key")
		}
		kp.pub = ed25519.PublicKey(pubBytes)
		kp.priv = ed25519.PrivateKey(privBytes)
		kp.DeviceID = DeriveDeviceID(kp.pub)
		return &kp, nil
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	kp := &KeyPair{
		DeviceID:   DeriveDeviceID(pub),
		PublicKey:  base64.StdEncoding.EncodeToString(pub),
		PrivateKey: base64.StdEncoding.EncodeToString(priv),
		pub:        pub,
		priv:       priv,
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	raw, err := json.MarshalIndent(kp, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, err
	}
	return kp, nil
}

func (kp *KeyPair) Sign(message []byte) string {
	sig := ed25519.Sign(kp.priv, message)
	return base64.StdEncoding.EncodeToString(sig)
}

func VerifySignature(pubKeyB64 string, message []byte, sigB64 string) error {
	pubBytes, err := base64.StdEncoding.DecodeString(pubKeyB64)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("invalid signature")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), message, sigBytes) {
		return fmt.Errorf("signature verification failed")
	}
	return nil
}
