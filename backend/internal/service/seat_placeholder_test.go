//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlaceholderNameOfSeatGroup(t *testing.T) {
	for name, want := range map[string]string{
		"Standard:a@x.com": "Standard", "Standard x 2:a@x.com": "Standard x 2", "Premium:a@x.com#2": "Premium", "Premium x 3:a@x.com": "Premium x 3",
		"Standard": "", "Idle:Standard": "", "Standard:": "", "Other:a@x.com": "",
	} {
		got, ok := PlaceholderNameOfSeatGroup(name)
		require.Equal(t, want, got, name)
		require.Equal(t, want != "", ok, name)
	}
}

func TestPaymentOrderNoteCount(t *testing.T) {
	require.Zero(t, PaymentOrderNoteCount(""))
	require.Equal(t, 1, PaymentOrderNoteCount("payment order 56"))
	require.Equal(t, 2, PaymentOrderNoteCount("payment order 56\r\nmanual note\npayment order 57\r\n"))
	require.Zero(t, PaymentOrderNoteCount("see payment order 56 above"))
}
