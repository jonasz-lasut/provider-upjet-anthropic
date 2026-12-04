// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package upstream

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// PlaceholderID is the identifier upjet puts in the Terraform state of a
// managed resource that has no external name yet, that is, one that has not
// been created. upjet reads every resource before it decides to create it, and
// the Anthropic API answers a malformed identifier with 400 rather than 404,
// which the Terraform provider reports as an error. A read of PlaceholderID is
// therefore answered here, without a request.
const PlaceholderID = "crossplane-not-yet-created"

// identifierAttribute is the Terraform attribute that holds the identifier.
const identifierAttribute = "id"

// placeholderGuard wraps a resource so that reading PlaceholderID reports the
// resource as missing. Everything else goes to the wrapped resource.
//
// Embedding resource.Resource hides the optional interfaces of the wrapped
// resource, so each one the upstream resources implement is forwarded below.
// TestGuardForwardsEveryOptionalInterface fails when an upstream release adds
// one that is missing here.
type placeholderGuard struct {
	resource.Resource
}

var (
	_ resource.ResourceWithConfigure        = (*placeholderGuard)(nil)
	_ resource.ResourceWithConfigValidators = (*placeholderGuard)(nil)
	_ resource.ResourceWithImportState      = (*placeholderGuard)(nil)
	_ resource.ResourceWithModifyPlan       = (*placeholderGuard)(nil)
	_ resource.ResourceWithMoveState        = (*placeholderGuard)(nil)
	_ resource.ResourceWithUpgradeState     = (*placeholderGuard)(nil)
	_ resource.ResourceWithValidateConfig   = (*placeholderGuard)(nil)
)

func (g *placeholderGuard) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if hasPlaceholderID(req.State.Raw) {
		resp.State.RemoveResource(ctx)
		return
	}
	g.Resource.Read(ctx, req, resp)
}

// hasPlaceholderID reports whether a Terraform state holds PlaceholderID as
// its identifier. It reads the raw value, so it does not depend on the
// framework type the resource declares for the attribute.
func hasPlaceholderID(state tftypes.Value) bool {
	if state.IsNull() || !state.IsKnown() {
		return false
	}
	attributes := map[string]tftypes.Value{}
	if err := state.As(&attributes); err != nil {
		return false
	}
	id, ok := attributes[identifierAttribute]
	if !ok || id.IsNull() || !id.IsKnown() {
		return false
	}
	var value string
	if err := id.As(&value); err != nil {
		return false
	}
	return value == PlaceholderID
}

func (g *placeholderGuard) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if r, ok := g.Resource.(resource.ResourceWithConfigure); ok {
		r.Configure(ctx, req, resp)
	}
}

func (g *placeholderGuard) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	if r, ok := g.Resource.(resource.ResourceWithConfigValidators); ok {
		return r.ConfigValidators(ctx)
	}
	return nil
}

func (g *placeholderGuard) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if r, ok := g.Resource.(resource.ResourceWithImportState); ok {
		r.ImportState(ctx, req, resp)
		return
	}
	resp.Diagnostics.AddError("Resource import not implemented", "This resource does not support import.")
}

func (g *placeholderGuard) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if r, ok := g.Resource.(resource.ResourceWithModifyPlan); ok {
		r.ModifyPlan(ctx, req, resp)
	}
}

func (g *placeholderGuard) MoveState(ctx context.Context) []resource.StateMover {
	if r, ok := g.Resource.(resource.ResourceWithMoveState); ok {
		return r.MoveState(ctx)
	}
	return nil
}

func (g *placeholderGuard) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	if r, ok := g.Resource.(resource.ResourceWithUpgradeState); ok {
		return r.UpgradeState(ctx)
	}
	return nil
}

func (g *placeholderGuard) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if r, ok := g.Resource.(resource.ResourceWithValidateConfig); ok {
		r.ValidateConfig(ctx, req, resp)
	}
}
