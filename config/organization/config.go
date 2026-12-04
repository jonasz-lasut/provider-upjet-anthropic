// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

// Package organization configures the Admin API resources of an organization.
package organization

import (
	"github.com/crossplane/upjet/v2/pkg/config"
)

// Terraform names of the resources other resources refer to.
const (
	externalKey      = "anthropic_external_key"
	federationIssuer = "anthropic_federation_issuer"
	federationRule   = "anthropic_federation_rule"
	rbacGroup        = "anthropic_rbac_group"
	serviceAccount   = "anthropic_service_account"
	workspace        = "anthropic_workspace"
)

// Configure adds the cross-resource references of the organization group. It
// is registered for both the cluster-scoped and the namespaced provider.
// Every reference resolves to the external name of its target, which is the
// identifier the Anthropic API assigned.
func Configure(p *config.Provider) {
	p.AddResourceConfigurator(workspace, func(r *config.Resource) {
		r.References["external_key_id"] = config.Reference{TerraformName: externalKey}
	})

	p.AddResourceConfigurator("anthropic_workspace_member", func(r *config.Resource) {
		r.References["workspace_id"] = config.Reference{TerraformName: workspace}
	})

	p.AddResourceConfigurator("anthropic_workspace_service_account", func(r *config.Resource) {
		r.References["workspace_id"] = config.Reference{TerraformName: workspace}
		r.References["service_account_id"] = config.Reference{TerraformName: serviceAccount}
	})

	p.AddResourceConfigurator(federationRule, func(r *config.Resource) {
		r.References["issuer_id"] = config.Reference{TerraformName: federationIssuer}
		r.References["workspace_id"] = config.Reference{TerraformName: workspace}
		r.References["target.service_account.service_account_id"] = config.Reference{TerraformName: serviceAccount}
	})

	p.AddResourceConfigurator("anthropic_federation_rule_workspace", func(r *config.Resource) {
		r.References["federation_rule_id"] = config.Reference{TerraformName: federationRule}
		r.References["workspace_id"] = config.Reference{TerraformName: workspace}
	})

	p.AddResourceConfigurator("anthropic_rbac_group_member", func(r *config.Resource) {
		r.References["rbac_group_id"] = config.Reference{TerraformName: rbacGroup}
	})

	p.AddResourceConfigurator("anthropic_beta_spend_limit", func(r *config.Resource) {
		r.References["scope.workspace.workspace_id"] = config.Reference{TerraformName: workspace}
	})

	p.AddResourceConfigurator("anthropic_beta_telemetry_destination", func(r *config.Resource) {
		r.References["workspaces.include.workspace_ids"] = config.Reference{TerraformName: workspace}
		r.References["workspaces.exclude.workspace_ids"] = config.Reference{TerraformName: workspace}
	})
}
