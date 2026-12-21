// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"os"
	"testing"
)

func TestAccProvider_Configure(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Set TF_ACC=1 to run acceptance tests")
	}
	if os.Getenv("SIGNOZ_ENDPOINT") == "" || os.Getenv("SIGNOZ_API_KEY") == "" {
		t.Skip("SIGNOZ_ENDPOINT and SIGNOZ_API_KEY required for acceptance tests")
	}
	// Full acceptance tests can be added when a stable test SigNoz instance is available.
}
