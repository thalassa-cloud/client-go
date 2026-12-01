package kms

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKmsKeyTypeIsValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		keyType KmsKeyType
		valid   bool
	}{
		{name: "aes256", keyType: KmsKeyTypeAES256GCM96, valid: true},
		{name: "xchacha20", keyType: KmsKeyTypeXChaCha20Poly1305, valid: true},
		{name: "mldsa-44", keyType: KmsKeyTypeMLDSA44, valid: true},
		{name: "mldsa-65", keyType: KmsKeyTypeMLDSA65, valid: true},
		{name: "mldsa-87", keyType: KmsKeyTypeMLDSA87, valid: true},
		{name: "hmac-sha512", keyType: KmsKeyTypeHMACSHA512, valid: true},
		{name: "invalid", keyType: KmsKeyType("not-a-key"), valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.valid, tt.keyType.IsValid())
		})
	}
}
