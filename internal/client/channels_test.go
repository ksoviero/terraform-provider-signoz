// SPDX-License-Identifier: MPL-2.0

package client_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/ksoviero/terraform-provider-signoz/internal/client"
)

func TestChannelKind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, config, kind, err string }{
		{"v2", `{"kind":"webhook","spec":{"url":"https://example.com"}}`, "webhook", ""},
		{"v1", `{"webhook_configs":[{"url":"https://example.com"}]}`, "", "before 1.0"},
		{"extra key", `{"kind":"webhook","spec":{},"name":"x"}`, "", "not name"},
		{"kind in another case", `{"kind":"Slack","spec":{}}`, "", "lower case"},
		{"no kind", `{"spec":{}}`, "", "config.kind"},
		{"no spec", `{"kind":"webhook"}`, "", "config.spec"},
		{"spec isn't an object", `{"kind":"webhook","spec":[]}`, "", "config.spec"},
		{"not JSON", `x`, "", "JSON object"},
		{"null", `null`, "", "config.kind"},
	} {
		kind, err := client.ChannelKind(tc.config)
		if kind != tc.kind {
			t.Errorf("%s: kind %q, want %q", tc.name, kind, tc.kind)
		}
		if (err == nil) != (tc.err == "") || (err != nil && !strings.Contains(err.Error(), tc.err)) {
			t.Errorf("%s: error %v, want %q", tc.name, err, tc.err)
		}
	}
}

func TestTidyChannelConfig(t *testing.T) {
	t.Parallel()
	got, err := client.TidyChannelConfig(`{"kind":"webhook","spec":{"url":"https://example.com","sendResolved":false,"username":"","password":"","bearerToken":""}}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"kind":"webhook","spec":{"sendResolved":false,"url":"https://example.com"}}`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

// Channels past the first page are listed too.
func TestListChannels_pages(t *testing.T) {
	t.Parallel()
	const total = 450
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		page := []map[string]string{}
		for i := offset; i < min(offset+min(limit, 200), total); i++ {
			page = append(page, map[string]string{"id": fmt.Sprint(i), "displayName": fmt.Sprint("ch ", i)})
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "success", "data": map[string]interface{}{"channels": page, "total": total}})
	}))
	defer srv.Close()
	c, err := client.New(srv.URL, "key", true)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ListChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, ch := range got {
		seen[ch.ID] = true
	}
	if len(got) != total || len(seen) != total {
		t.Fatalf("listed %d channels (%d distinct), want %d", len(got), len(seen), total)
	}
}
