package services

import (
	"encoding/base64"
	"testing"

	"github.com/google/uuid"
)

func TestModelStoreEncryptionRoundTripAndWorkspaceBinding(t *testing.T) {
	store := NewModelStore(nil, base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")), "fallback")
	workspace := uuid.New()
	ciphertext, nonce, err := store.seal(workspace, "test-api-key")
	if err != nil {
		t.Fatal(err)
	}
	if len(ciphertext) == 0 || string(ciphertext) == "test-api-key" {
		t.Fatal("credential was not encrypted")
	}
	plaintext, err := store.open(workspace, ciphertext, nonce)
	if err != nil || plaintext != "test-api-key" {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, err := store.open(uuid.New(), ciphertext, nonce); err == nil {
		t.Fatal("ciphertext was accepted under another workspace")
	}
	nonce[0] ^= 1
	if _, err := store.open(workspace, ciphertext, nonce); err == nil {
		t.Fatal("tampered nonce was accepted")
	}
}

func TestModelStoreBlankCredentialDoesNotCreateCiphertext(t *testing.T) {
	store := NewModelStore(nil, "", "fallback")
	ciphertext, nonce, err := store.seal(uuid.New(), "")
	if err != nil || ciphertext != nil || nonce != nil {
		t.Fatalf("blank credential must preserve existing secret: %v", err)
	}
}
