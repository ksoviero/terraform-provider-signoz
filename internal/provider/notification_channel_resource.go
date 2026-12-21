// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ksoviero/terraform-provider-signoz/internal/client"
)

var (
	_ resource.Resource                = &NotificationChannelResource{}
	_ resource.ResourceWithImportState = &NotificationChannelResource{}
	_ validator.String                 = channelConfigShape{}
)

func NewNotificationChannelResource() resource.Resource {
	return &NotificationChannelResource{}
}

type NotificationChannelResource struct {
	client *client.Client
}

type notificationChannelModel struct {
	ID        types.String         `tfsdk:"id"`
	Name      types.String         `tfsdk:"name"`
	Config    jsontypes.Normalized `tfsdk:"config"`
	Type      types.String         `tfsdk:"type"`
	Data      jsontypes.Normalized `tfsdk:"data"`
	CreatedAt types.String         `tfsdk:"created_at"`
	UpdatedAt types.String         `tfsdk:"updated_at"`
}

func (r *NotificationChannelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_channel"
}

func (r *NotificationChannelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	config := normalizedJSONAttributeSensitive(docChannelConfig, true, true)
	config.Validators = []validator.String{channelConfigShape{}}
	resp.Schema = schema.Schema{
		MarkdownDescription: docChannelIntro,
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: docChannelName + docChannelRename,
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"config": config,
			"id": schema.StringAttribute{
				MarkdownDescription: docID,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: docChannelType,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					sameKindKeepsType{},
				},
			},
			"data": normalizedJSONComputedSensitive(docChannelData),
			"created_at": schema.StringAttribute{
				MarkdownDescription: docCreatedAt,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: docUpdatedAt,
				Computed:            true,
			},
		},
	}
}

func (r *NotificationChannelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("expected *client.Client, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func modelFromChannel(ch *client.Channel) (notificationChannelModel, error) {
	kind, err := client.ChannelKind(string(ch.Config))
	if err != nil {
		return notificationChannelModel{}, err
	}
	config, err := client.TidyChannelConfig(string(ch.Config))
	if err != nil {
		return notificationChannelModel{}, err
	}
	data, err := client.CanonicalJSON(string(ch.Config))
	if err != nil {
		return notificationChannelModel{}, err
	}
	return notificationChannelModel{
		ID:        types.StringValue(ch.ID),
		Name:      types.StringValue(ch.DisplayName),
		Config:    newNormalizedJSON(config),
		Type:      types.StringValue(kind),
		Data:      newNormalizedJSON(data),
		CreatedAt: types.StringValue(ch.CreatedAt),
		UpdatedAt: types.StringValue(ch.UpdatedAt),
	}, nil
}

func (r *NotificationChannelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notificationChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	ch, err := r.client.CreateChannel(ctx, plan.Name.ValueString(), plan.Config.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("SigNoz API error", err.Error())
		return
	}

	state, err := modelFromChannel(ch)
	if err != nil {
		resp.Diagnostics.AddError("Internal error", err.Error())
		return
	}
	state = settled(plan, state, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *NotificationChannelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state notificationChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	imported := readImported(ctx, req, resp)

	ch, err := r.client.GetChannel(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("SigNoz API error", err.Error())
		return
	}

	out, err := modelFromChannel(ch)
	if err != nil {
		resp.Diagnostics.AddError("Internal error", err.Error())
		return
	}
	// State from a provider before 1.0 has the v1 API's *_configs form, with nothing to compare:
	// it's read as after an import, so a config that sets what the channel has plans no change
	// (one that leaves some to SigNoz's defaults shows a single update)
	_, notV2 := client.ChannelKind(state.Config.ValueString())
	// Otherwise the config in state is compared with the API's on the fields it sets only, so the
	// defaults SigNoz adds never show as drift, but a change to a field the config sets does
	// (shapedForState)
	shaped, err := shapedForState(state.Config.StringValue, string(ch.Config), out.Config.ValueString(), imported || notV2 != nil, client.ChannelValuesEquivalent)
	if err != nil {
		resp.Diagnostics.AddError("Internal error", err.Error())
		return
	}
	out.Config = jsontypes.Normalized{StringValue: shaped}
	out = refreshed(state, out, imported, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

func (r *NotificationChannelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state notificationChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}

	ch, err := r.client.UpdateChannel(ctx, state.ID.ValueString(), plan.Config.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("SigNoz API error", err.Error())
		return
	}

	out, err := modelFromChannel(ch)
	if err != nil {
		resp.Diagnostics.AddError("Internal error", err.Error())
		return
	}
	out = settled(plan, out, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

func (r *NotificationChannelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state notificationChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.DeleteChannel(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("SigNoz API error", err.Error())
	}
}

func (r *NotificationChannelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
	markImported(ctx, resp)
}

// channelConfigShape rejects a config that isn't {kind, spec} when planning, above all the
// *_configs form from before 1.0.
type channelConfigShape struct{}

func (channelConfigShape) Description(context.Context) string {
	return "A JSON object with kind and spec."
}

func (v channelConfigShape) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (channelConfigShape) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := client.ChannelKind(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid configuration", err.Error())
	}
}

// sameKindKeepsType plans a channel's type as it is unless the config's kind changes, when it's
// "known after apply" (issue #17): the API derives the type from the kind, so promising the old
// one for a new kind failed the apply.
type sameKindKeepsType struct{}

func (sameKindKeepsType) Description(context.Context) string {
	return "Keeps the type in the plan unless the config's kind changes."
}

func (m sameKindKeepsType) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (sameKindKeepsType) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	var planned jsontypes.Normalized
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("config"), &planned)...)
	if resp.Diagnostics.HasError() || planned.IsUnknown() || planned.IsNull() {
		return
	}
	if kind, err := client.ChannelKind(planned.ValueString()); err == nil && kind == req.StateValue.ValueString() {
		resp.PlanValue = req.StateValue
	}
}
