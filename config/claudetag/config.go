// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

// Package claudetag configures the Claude Tag resources.
package claudetag

import (
	"github.com/crossplane/upjet/v2/pkg/config"
)

// Terraform names of the resources other resources refer to.
const (
	environment    = "anthropic_beta_environment"
	slackChannel   = "anthropic_beta_claude_tag_slack_channel"
	slackWorkspace = "anthropic_beta_claude_tag_slack_workspace"
)

// Configure adds the cross-resource references of the claudetag group. It is
// registered for both the cluster-scoped and the namespaced provider. Every
// reference resolves to the external name of its target.
func Configure(p *config.Provider) {
	p.AddResourceConfigurator("anthropic_beta_claude_tag_bundle_target", func(r *config.Resource) {
		r.References["slack_channel_id"] = config.Reference{TerraformName: slackChannel}
		r.References["slack_workspace_id"] = config.Reference{TerraformName: slackWorkspace}
	})

	p.AddResourceConfigurator(slackChannel, func(r *config.Resource) {
		r.References["settings.environment_id"] = config.Reference{TerraformName: environment}
		r.References["slack.workspace_id"] = config.Reference{TerraformName: slackWorkspace}
	})

	p.AddResourceConfigurator(slackWorkspace, func(r *config.Resource) {
		r.References["settings.environment_id"] = config.Reference{TerraformName: environment}
	})
}
