// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/ksoviero/terraform-provider-signoz/internal/client"
)

// fakeChannelAPI is SigNoz v0.156's v2 channel API for one channel: it takes {kind, spec} only,
// fills in the defaults, can't rename a channel, and answers 404 on the v1 API.
type fakeChannelAPI struct {
	mu     sync.Mutex
	next   int
	id     string
	name   string
	config map[string]interface{}
}

func (f *fakeChannelAPI) store(config interface{}) {
	f.config = config.(map[string]interface{})
	spec := f.config["spec"].(map[string]interface{})
	defaults := map[string]interface{}{"sendResolved": true}
	if f.config["kind"] == "webhook" {
		defaults["username"], defaults["password"], defaults["bearerToken"] = "", "", ""
	} else {
		defaults["title"] = `{{ template "slack.default.title" . }}`
	}
	for k, v := range defaults {
		if spec[k] == nil { // null is unset, as for SigNoz
			spec[k] = v
		}
	}
}

func (f *fakeChannelAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const base = "/api/v2/notification_channels"
	var body map[string]interface{}
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	reply := func(status int, d interface{}) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "success", "data": d})
	}
	channel := func() map[string]interface{} {
		return map[string]interface{}{"id": f.id, "name": "generated-x1y2", "displayName": f.name, "config": f.config, "createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-01T00:00:00Z"}
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == base:
		if body["generateName"] != true || len(body) != 3 {
			http.Error(w, "bad create body", http.StatusBadRequest)
			return
		}
		f.next++
		f.id, f.name = fmt.Sprintf("ch-%d", f.next), body["displayName"].(string)
		f.store(body["config"])
		reply(http.StatusCreated, channel())
	case r.Method == http.MethodGet && r.URL.Path == base:
		reply(http.StatusOK, map[string]interface{}{"channels": []interface{}{map[string]interface{}{"id": f.id, "name": "generated-x1y2", "displayName": f.name, "kind": f.config["kind"], "createdAt": "2024-01-01T00:00:00Z", "updatedAt": "2024-01-01T00:00:00Z"}}, "total": 1})
	case f.id == "" || r.URL.Path != base+"/"+f.id:
		http.NotFound(w, r)
	case r.Method == http.MethodPut:
		if len(body) != 1 {
			http.Error(w, "an update takes only config", http.StatusBadRequest)
			return
		}
		f.store(body["config"])
		reply(http.StatusOK, channel())
	case r.Method == http.MethodGet:
		reply(http.StatusOK, channel())
	case r.Method == http.MethodDelete:
		f.id = ""
		w.WriteHeader(http.StatusNoContent)
	}
}

func channelProvider(url string) string {
	return `
provider "signoz" {
  endpoint = "` + url + `"
  api_key  = "test"
}
`
}

func channelConfig(url, name, config string) string {
	return channelProvider(url) + `
resource "signoz_notification_channel" "test" {
  name   = "` + name + `"
  config = jsonencode(` + config + `)
}
`
}

func slackConfig(channel string) string {
	return `{ kind = "slack", spec = { apiUrl = "https://example.com/x", channel = "` + channel + `" } }`
}

const webhookConfig = `{ kind = "webhook", spec = { url = "https://example.com/hook", sendResolved = true } }`

func channelFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){"signoz": providerserver.NewProtocol6WithError(New("test")())}
}

// Changing a channel's config or kind updates it, and changing its name replaces it, with data and
// type read back from the API as they are after the change (issue #17). Each step also checks that
// planning again finds nothing to change, so the defaults SigNoz adds aren't drift.
func TestNotificationChannel_updates(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform isn't on PATH")
	}
	api := &fakeChannelAPI{}
	srv := httptest.NewServer(api)
	defer srv.Close()
	const addr = "signoz_notification_channel.test"
	attr := func(k, v string) resource.TestCheckFunc { return resource.TestCheckResourceAttr(addr, k, v) }
	dataHas := func(s string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttrWith(addr, "data", func(v string) error {
			if !strings.Contains(v, s) {
				return fmt.Errorf("data %s doesn't have %s", v, s)
			}
			return nil
		})
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: channelFactories(),
		Steps: []resource.TestStep{
			{Config: channelConfig(srv.URL, "Alerts #a", slackConfig("#a")), Check: attr("id", "ch-1")},
			{
				Config: channelConfig(srv.URL, "Alerts #a", slackConfig("#b")),
				Check:  resource.ComposeTestCheckFunc(attr("id", "ch-1"), dataHas(`#b`)),
			},
			{
				Config: channelConfig(srv.URL, "Renamed", slackConfig("#b")),
				Check:  resource.ComposeTestCheckFunc(attr("id", "ch-2"), attr("name", "Renamed")),
			},
			{
				Config: channelConfig(srv.URL, "Renamed", webhookConfig),
				Check:  resource.ComposeTestCheckFunc(attr("id", "ch-2"), attr("type", "webhook")),
			},
			{Config: channelConfig(srv.URL, "Renamed", `{ kind = "webhook", spec = { url = "https://example.com/hook", bearerToken = null, sendResolved = null } }`)},
			{Config: channelConfig(srv.URL, "Renamed", webhookConfig)},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config: channelConfig(srv.URL, "Renamed", webhookConfig) + `
data "signoz_notification_channel" "one" { name = signoz_notification_channel.test.name }
data "signoz_notification_channels" "all" { depends_on = [signoz_notification_channel.test] }
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.signoz_notification_channel.one", "id", "ch-2"),
					resource.TestCheckResourceAttr("data.signoz_notification_channels.all", "channels.0.type", "webhook"),
				),
			},
		},
	})
}

// A config in the form from before 1.0 fails when planning, with what to write instead.
func TestNotificationChannel_v1Config(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform isn't on PATH")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: channelFactories(),
		Steps: []resource.TestStep{{
			Config:      channelConfig("http://127.0.0.1:1", "x", `{ webhook_configs = [{ url = "https://example.com/hook" }] }`),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)before\s+1\.0`),
		}},
	})
}

// State written by a provider before 1.0 has the *_configs form. Refreshing it takes the API's v2
// config, without the settings left empty, so a config that sets the rest plans no change.
func TestNotificationChannel_stateBeforeV1(t *testing.T) {
	ctx := context.Background()
	api := &fakeChannelAPI{id: "ch-1", name: "Webhook"}
	api.store(map[string]interface{}{"kind": "webhook", "spec": map[string]interface{}{"url": "https://example.com/hook"}})
	srv := httptest.NewServer(api)
	defer srv.Close()
	c, err := client.New(srv.URL, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	r := &NotificationChannelResource{client: c}
	var sch fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &sch)
	state := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(sch.Schema.Type().TerraformType(ctx), nil)}
	if d := state.Set(ctx, &notificationChannelModel{
		ID:        types.StringValue("ch-1"),
		Name:      types.StringValue("Webhook"),
		Config:    newNormalizedJSON(`{"webhook_configs":[{"send_resolved":true,"url":"https://example.com/hook"}]}`),
		Type:      types.StringValue("webhook"),
		Data:      newNormalizedJSON(`{"name":"Webhook","webhook_configs":[{"send_resolved":true,"url":"https://example.com/hook"}]}`),
		CreatedAt: types.StringValue("2024-01-01T00:00:00Z"),
		UpdatedAt: types.StringValue("2024-01-01T00:00:00Z"),
	}); d.HasError() {
		t.Fatal(d)
	}
	resp := fwresource.ReadResponse{State: state}
	r.Read(ctx, fwresource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	var got notificationChannelModel
	if d := resp.State.Get(ctx, &got); d.HasError() {
		t.Fatal(d)
	}
	if want := `{"kind":"webhook","spec":{"sendResolved":true,"url":"https://example.com/hook"}}`; got.Config.ValueString() != want {
		t.Fatalf("config in state is %s, want %s", got.Config.ValueString(), want)
	}
}

// An empty description or labels map, which the API leaves out, applies and stays as configured.
func TestAlertRule_emptyValues(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform isn't on PATH")
	}
	api := &fakeRuleAPI{rules: map[string]map[string]interface{}{}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	cfg := strings.Replace(alertRuleConfig(srv.URL, `{}`), `rule_type  = "threshold_rule"`, `rule_type  = "threshold_rule"
  description = ""
  labels      = {}`, 1)
	if !strings.Contains(cfg, `description = ""`) {
		t.Fatal("the configuration has no empty description: alertRuleConfig changed")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){"signoz": providerserver.NewProtocol6WithError(New("test")())},
		Steps:                    []resource.TestStep{{Config: cfg}},
	})
}
