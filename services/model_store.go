// Package services — model_store.go: encrypted workspace AI credentials.
package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ModelProvider contains one workspace's AI drafting configuration. APIKey is
// populated only for server-side provider calls and is never serialized.
type ModelProvider struct {
	WorkspaceID uuid.UUID
	Provider    string
	Model       string
	Enabled     bool
	APIKey      string `json:"-"`
	Configured  bool
	UpdatedAt   time.Time
}

// ModelStore encrypts API keys with AES-GCM. Ciphertext is bound to both the
// workspace and provider so it cannot be replayed in another workspace.
type ModelStore struct {
	db  *Pool
	key []byte
}

func NewModelStore(db *Pool, configuredKey, jwtFallback string) *ModelStore {
	key := []byte(strings.TrimSpace(configuredKey))
	if decoded, err := base64.StdEncoding.DecodeString(string(key)); err == nil && len(decoded) == 32 {
		key = decoded
	} else if len(key) == 0 {
		// Local/backward-compatible fallback. Production deployments should set
		// AI_ENCRYPTION_KEY to an independent random 32-byte base64 value.
		key = []byte(jwtFallback + ":ai-provider-encryption")
	}
	digest := sha256.Sum256(key)
	return &ModelStore{db: db, key: digest[:]}
}

func (s *ModelStore) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *ModelStore) seal(workspaceID uuid.UUID, plaintext string) (ciphertext, nonce []byte, err error) {
	if plaintext == "" {
		return nil, nil, nil
	}
	aead, err := s.aead()
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, err
	}
	aad := []byte(workspaceID.String() + ":google_gemini")
	return aead.Seal(nil, nonce, []byte(plaintext), aad), nonce, nil
}

func (s *ModelStore) open(workspaceID uuid.UUID, ciphertext, nonce []byte) (string, error) {
	if len(ciphertext) == 0 {
		return "", nil
	}
	aead, err := s.aead()
	if err != nil {
		return "", err
	}
	if len(nonce) != aead.NonceSize() {
		return "", fmt.Errorf("decrypt AI credential: invalid nonce length %d", len(nonce))
	}
	plaintext, err := aead.Open(nil, nonce, ciphertext, []byte(workspaceID.String()+":google_gemini"))
	if err != nil {
		return "", fmt.Errorf("decrypt AI credential: %w", err)
	}
	return string(plaintext), nil
}

// Get returns pgx.ErrNoRows when this workspace has not saved a configuration.
// Organization transactions activate the existing row-level security context.
func (s *ModelStore) Get(ctx context.Context, orgID, userID uuid.UUID) (ModelProvider, error) {
	config := ModelProvider{Provider: "google_gemini", Model: "gemini-2.5-flash"}
	if s == nil || s.db == nil {
		return config, pgx.ErrNoRows
	}
	var ciphertext, nonce []byte
	err := s.db.OrgTx(ctx, orgID, userID, func(q Querier) error {
		return q.QueryRow(ctx, `SELECT workspace_id,provider,model,enabled,
			COALESCE(secret_ciphertext,''),COALESCE(secret_nonce,''),updated_at
			FROM ai_provider_configs WHERE workspace_id=client_workspace_id($1)`, orgID).
			Scan(&config.WorkspaceID, &config.Provider, &config.Model, &config.Enabled, &ciphertext, &nonce, &config.UpdatedAt)
	})
	if err != nil {
		return config, err
	}
	config.Configured = len(ciphertext) > 0
	config.APIKey, err = s.open(config.WorkspaceID, ciphertext, nonce)
	return config, err
}

// Save preserves the encrypted credential when apiKey is blank. The caller
// validates enablement against the existing credential before calling Save.
func (s *ModelStore) Save(ctx context.Context, orgID, userID uuid.UUID, model string, enabled bool, apiKey string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("AI provider store is unavailable")
	}
	return s.db.OrgTx(ctx, orgID, userID, func(q Querier) error {
		var workspaceID uuid.UUID
		if err := q.QueryRow(ctx, `SELECT client_workspace_id($1)`, orgID).Scan(&workspaceID); err != nil {
			return err
		}
		if workspaceID == uuid.Nil {
			return fmt.Errorf("organization has no workspace")
		}
		ciphertext, nonce, err := s.seal(workspaceID, strings.TrimSpace(apiKey))
		if err != nil {
			return err
		}
		// Dataservice JSON encodes []byte as base64. Decode explicitly so the
		// database receives raw bytes, not a base64 text representation.
		_, err = q.Exec(ctx, `INSERT INTO ai_provider_configs
			(workspace_id,provider,model,enabled,secret_ciphertext,secret_nonce,created_by,updated_by)
			VALUES($1,'google_gemini',$2,$3,decode($4,'base64'),decode($5,'base64'),$6,$6)
			ON CONFLICT(workspace_id) DO UPDATE SET model=EXCLUDED.model,enabled=EXCLUDED.enabled,
			secret_ciphertext=COALESCE(EXCLUDED.secret_ciphertext,ai_provider_configs.secret_ciphertext),
			secret_nonce=COALESCE(EXCLUDED.secret_nonce,ai_provider_configs.secret_nonce),
			updated_by=EXCLUDED.updated_by,updated_at=now()`,
			workspaceID, model, enabled, ciphertext, nonce, userID)
		return err
	})
}
