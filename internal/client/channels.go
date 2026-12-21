// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

const channelsPath = "/api/v2/notification_channels"

// channelsPageSize is the most channels the API lists at once.
const channelsPageSize = 200

// Channel is a SigNoz notification channel (GettableNotificationChannel). Alert rules and routing
// policies reference DisplayName, which is the provider's "name"; Name is an identifier SigNoz
// makes from it.
type Channel struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	DisplayName string          `json:"displayName"`
	Config      json.RawMessage `json:"config"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
}

// ListedChannel is a channel as the list returns it: without its config (ListedNotificationChannel).
type ListedChannel struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ListChannels returns every channel, page by page. They come without their config: GetChannel
// has it.
func (c *Client) ListChannels(ctx context.Context) ([]ListedChannel, error) {
	var all []ListedChannel
	for {
		var page struct {
			Channels []ListedChannel `json:"channels"`
			Total    int             `json:"total"`
		}
		path := fmt.Sprintf("%s?sort=created_at&order=asc&limit=%d&offset=%d", channelsPath, channelsPageSize, len(all))
		if _, err := c.DoJSON(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Channels...)
		if len(page.Channels) == 0 || len(all) >= page.Total {
			return all, nil
		}
	}
}

func (c *Client) GetChannel(ctx context.Context, id string) (*Channel, error) {
	var out Channel
	if _, err := c.DoJSON(ctx, http.MethodGet, channelsPath+"/"+id, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateChannel creates a channel shown as displayName, with SigNoz making its identifier.
func (c *Client) CreateChannel(ctx context.Context, displayName, config string) (*Channel, error) {
	body := map[string]interface{}{
		"displayName":  displayName,
		"generateName": true,
		"config":       json.RawMessage(config),
	}
	var out Channel
	if _, err := c.DoJSON(ctx, http.MethodPost, channelsPath, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateChannel replaces a channel's whole config. The API can't change its display name.
func (c *Client) UpdateChannel(ctx context.Context, id, config string) (*Channel, error) {
	body := map[string]interface{}{"config": json.RawMessage(config)}
	var out Channel
	if _, err := c.DoJSON(ctx, http.MethodPut, channelsPath+"/"+id, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteChannel(ctx context.Context, id string) error {
	_, err := c.DoJSON(ctx, http.MethodDelete, channelsPath+"/"+id, nil, nil)
	return err
}

// ChannelKind checks that config has the API's shape, {"kind": ..., "spec": {...}}, and returns
// its kind. The fields in spec are the API's to check.
func ChannelKind(config string) (string, error) {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(config), &m); err != nil {
		return "", fmt.Errorf("config must be a JSON object: %w", err)
	}
	var unknown []string
	for k := range m {
		if strings.HasSuffix(k, "_configs") {
			return "", fmt.Errorf("%q is the form provider versions before 1.0 took: config is now "+
				`{ kind = "webhook", spec = { url = "...", sendResolved = true } }, with one receiver's settings in camelCase (see the 1.0 upgrade notes in the resource's documentation)`, k)
		}
		if k != "kind" && k != "spec" {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return "", fmt.Errorf("config takes only kind and spec, not %s", strings.Join(unknown, ", "))
	}
	kind, _ := m["kind"].(string)
	if kind == "" {
		return "", fmt.Errorf("config.kind is required, as a string")
	}
	// SigNoz takes any case but stores its own, which would then differ from the config for good
	if tidy := strings.ToLower(strings.TrimSpace(kind)); kind != tidy {
		return "", fmt.Errorf("config.kind must be in lower case: %q, not %q", tidy, kind)
	}
	if _, ok := m["spec"].(map[string]interface{}); !ok {
		return "", fmt.Errorf("config.spec is required, as an object")
	}
	return kind, nil
}

// ChannelValuesEquivalent is the Equivalent for a channel's config. A field set to null is one left
// unset, for which SigNoz returns its default ("" for a webhook's bearerToken), and never drift.
func ChannelValuesEquivalent(path []string, want, got interface{}) bool {
	return want == nil || SameDuration(path, want, got)
}

// TidyChannelConfig returns config as canonical JSON without the empty fields the API writes out
// for settings a channel leaves unset (a webhook's "username": "").
func TidyChannelConfig(config string) (string, error) {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(config), &m); err != nil {
		return "", fmt.Errorf("channel config must be valid JSON: %w", err)
	}
	if spec, ok := m["spec"].(map[string]interface{}); ok {
		for k, v := range spec {
			// false is a value (sendResolved), not an unset field
			if _, isBool := v.(bool); !isBool && isZeroJSON(v) {
				delete(spec, k)
			}
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return CanonicalJSON(string(b))
}
