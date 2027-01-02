package mcpoauth

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.orx.me/apps/butter/internal/secretbox"
)

// keys seal tokens, client secrets and flows before they are stored.
//
// The key of the configuration file is used if there is one, since it is kept
// apart from the database. Without it, the master key of the database is, as for
// other credentials, and its ID then comes before the ciphertext:
// "<key id>:<ciphertext>". What has no ID was sealed with the configured key. The
// ID is not in a column of its own, which a Pod of an earlier version would leave
// as it was when it replaces the token.
type keys struct {
	configured string
	keyring    *secretbox.Keyring
}

// errKeyGone is not recorded in the connection, which works again as soon as the
// key is back.
var errKeyGone = fmt.Errorf("%w: it was sealed with mcp_oauth.encryption_key, which is not set any more", ErrAuthorizationRequired)

func (c Config) keys() keys {
	return keys{configured: strings.TrimSpace(c.EncryptionKey), keyring: c.Keyring}
}

// check reports whether something can be sealed. A configured key that is not
// valid is an error, and not a reason to use the other one.
func (k keys) check(ctx context.Context) error {
	_, err := k.seal(ctx, nil)
	return err
}

func (k keys) seal(ctx context.Context, plaintext []byte) (string, error) {
	if k.configured != "" {
		cipher, err := secretbox.NewCipher(k.configured)
		if err != nil {
			return "", fmt.Errorf("mcp_oauth.encryption_key: %w", err)
		}
		return cipher.Encrypt(plaintext)
	}
	ciphertext, id, err := k.keyring.Encrypt(ctx, plaintext)
	if err != nil {
		return "", err
	}
	return id + ":" + ciphertext, nil
}

// open returns what was sealed. Its error wraps secretbox.ErrUnreadable if trying
// again does not help.
func (k keys) open(ctx context.Context, sealed string) ([]byte, error) {
	if id, ciphertext, ok := strings.Cut(sealed, ":"); ok {
		return k.keyring.Decrypt(ctx, ciphertext, id)
	}
	if k.gone(sealed) {
		return nil, errKeyGone
	}
	cipher, err := secretbox.NewCipher(k.configured)
	if err != nil {
		return nil, fmt.Errorf("mcp_oauth.encryption_key: %w", err)
	}
	plaintext, err := cipher.Decrypt(sealed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", secretbox.ErrUnreadable, err)
	}
	return plaintext, nil
}

// gone reports whether sealed needs the configured key and there is none.
func (k keys) gone(sealed string) bool {
	return k.configured == "" && sealed != "" && !strings.Contains(sealed, ":")
}

func (k keys) sealToken(ctx context.Context, payload TokenPayload) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return k.seal(ctx, data)
}

func (k keys) openToken(ctx context.Context, sealed string) (TokenPayload, error) {
	data, err := k.open(ctx, sealed)
	if err != nil {
		return TokenPayload{}, err
	}
	var payload TokenPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return TokenPayload{}, fmt.Errorf("%w: %w", secretbox.ErrUnreadable, err)
	}
	return payload, nil
}
