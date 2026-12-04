// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

// Package managedagents configures the Claude Managed Agents resources.
package managedagents

import (
	"github.com/crossplane/upjet/v2/pkg/config"
)

// Terraform names of the resources other resources refer to.
const (
	agent       = "anthropic_beta_agent"
	environment = "anthropic_beta_environment"
	memoryStore = "anthropic_beta_memory_store"
	skill       = "anthropic_skill"
	tunnel      = "anthropic_beta_tunnel"
	vault       = "anthropic_beta_vault"
)

// Configure adds the cross-resource references of the managedagents group.
// It is registered for both the cluster-scoped and the namespaced provider.
// Every reference resolves to the external name of its target, which is the
// identifier the Anthropic API assigned.
func Configure(p *config.Provider) {
	p.AddResourceConfigurator(agent, func(r *config.Resource) {
		r.References["skills.custom.skill_id"] = config.Reference{TerraformName: skill}
		r.References["multiagent.coordinator.agents.agent.id"] = config.Reference{TerraformName: agent}
		r.References["multiagent.multiagent_20261001.subagents.enabled.predefined_agents.agent.id"] = config.Reference{TerraformName: agent}
		r.References["multiagent.multiagent_20261001.workflows.enabled.predefined_agents.agent.id"] = config.Reference{TerraformName: agent}
	})

	p.AddResourceConfigurator("anthropic_beta_deployment", func(r *config.Resource) {
		r.References["agent.agent.id"] = config.Reference{TerraformName: agent}
		r.References["environment_id"] = config.Reference{TerraformName: environment}
		r.References["vault_ids"] = config.Reference{TerraformName: vault}
		r.References["resources.memory_store.memory_store_id"] = config.Reference{TerraformName: memoryStore}
	})

	p.AddResourceConfigurator("anthropic_beta_memory", func(r *config.Resource) {
		r.References["memory_store_id"] = config.Reference{TerraformName: memoryStore}
	})

	p.AddResourceConfigurator("anthropic_beta_tunnel_certificate", func(r *config.Resource) {
		r.References["tunnel_id"] = config.Reference{TerraformName: tunnel}
	})

	p.AddResourceConfigurator("anthropic_beta_vault_credential", func(r *config.Resource) {
		r.References["vault_id"] = config.Reference{TerraformName: vault}
	})
}
