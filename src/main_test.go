package main

import "testing"

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, inn, device, password, paymentType, wantError string
	}{
		{"invalid INN", "12345678901X", "test-device", "test-password", "", "NPD_INN (12 digits), NPD_DEVICE_ID and NPD_PASSWORD are required"},
		{"missing device", "123456789012", "", "test-password", "", "NPD_INN (12 digits), NPD_DEVICE_ID and NPD_PASSWORD are required"},
		{"missing password", "123456789012", "test-device", "", "", "NPD_INN (12 digits), NPD_DEVICE_ID and NPD_PASSWORD are required"},
		{"invalid payment type", "123456789012", "test-device", "test-password", "other", "NPD_PAYMENT_TYPE must be WIRE or CASH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NPD_INN", tc.inn)
			t.Setenv("NPD_DEVICE_ID", tc.device)
			t.Setenv("NPD_PASSWORD", tc.password)
			t.Setenv("NPD_PAYMENT_TYPE", tc.paymentType)

			if err := run(); err == nil || err.Error() != tc.wantError {
				t.Fatalf("run() = %v, want %q", err, tc.wantError)
			}
		})
	}
}
