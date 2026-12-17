// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"github.com/crossplane/upjet/v2/pkg/config"
)

// GroupKindOverrides overrides the group and kind of the resource if it matches
// any entry in the GroupMap.
func GroupKindOverrides() config.ResourceOption {
	return func(r *config.Resource) {
		if f, ok := GroupMap[r.Name]; ok {
			r.ShortGroup, r.Kind = f(r.Name)
		}
	}
}

// GroupKindCalculator returns the correct group and kind name for given TF
// resource.
type GroupKindCalculator func(resource string) (string, string)

// KnownGroupKind returns a GroupKindCalculator that assigns the given static
// group and kind regardless of the resource name.
func KnownGroupKind(group, kind string) GroupKindCalculator {
	return func(string) (string, string) { return group, kind }
}

// API groups. A group names the product area a resource belongs to, never the
// maturity of its API: the upstream provider marks beta resources with a
// "beta_" prefix and drops it when the API becomes generally available, and a
// kind must not move to another group when that happens.
const (
	// groupManagedAgents holds the Claude Managed Agents resources, which live
	// in a workspace and are managed with a workspace API key.
	groupManagedAgents = "managedagents"
	// groupOrganization holds the Admin API resources of an organization.
	groupOrganization = "organization"
	// groupClaudeTag holds the Claude Tag resources of an Enterprise
	// organization.
	groupClaudeTag = "claudetag"
)

// GroupMap assigns the group and kind of every generated resource. Every
// resource is listed, because the default derivation (first word after the
// prefix is the group) would put most of them in a "beta" group.
var GroupMap = map[string]GroupKindCalculator{
	"anthropic_beta_agent":              KnownGroupKind(groupManagedAgents, "Agent"),
	"anthropic_beta_deployment":         KnownGroupKind(groupManagedAgents, "Deployment"),
	"anthropic_beta_environment":        KnownGroupKind(groupManagedAgents, "Environment"),
	"anthropic_beta_memory":             KnownGroupKind(groupManagedAgents, "MemoryStoreMemory"),
	"anthropic_beta_memory_store":       KnownGroupKind(groupManagedAgents, "MemoryStore"),
	"anthropic_beta_tunnel":             KnownGroupKind(groupManagedAgents, "Tunnel"),
	"anthropic_beta_tunnel_certificate": KnownGroupKind(groupManagedAgents, "TunnelCertificate"),
	"anthropic_beta_vault":              KnownGroupKind(groupManagedAgents, "Vault"),
	"anthropic_beta_vault_credential":   KnownGroupKind(groupManagedAgents, "VaultCredential"),
	"anthropic_skill":                   KnownGroupKind(groupManagedAgents, "Skill"),

	"anthropic_beta_organization_webhook":  KnownGroupKind(groupOrganization, "OrganizationWebhook"),
	"anthropic_beta_spend_limit":           KnownGroupKind(groupOrganization, "SpendLimit"),
	"anthropic_beta_telemetry_destination": KnownGroupKind(groupOrganization, "TelemetryDestination"),
	"anthropic_compliance_settings":        KnownGroupKind(groupOrganization, "ComplianceSettings"),
	"anthropic_external_key":               KnownGroupKind(groupOrganization, "ExternalKey"),
	"anthropic_federation_issuer":          KnownGroupKind(groupOrganization, "FederationIssuer"),
	"anthropic_federation_rule":            KnownGroupKind(groupOrganization, "FederationRule"),
	"anthropic_federation_rule_workspace":  KnownGroupKind(groupOrganization, "FederationRuleWorkspace"),
	"anthropic_rbac_group":                 KnownGroupKind(groupOrganization, "RBACGroup"),
	"anthropic_rbac_group_member":          KnownGroupKind(groupOrganization, "RBACGroupMember"),
	"anthropic_service_account":            KnownGroupKind(groupOrganization, "ServiceAccount"),
	"anthropic_workspace":                  KnownGroupKind(groupOrganization, "Workspace"),
	"anthropic_workspace_member":           KnownGroupKind(groupOrganization, "WorkspaceMember"),
	"anthropic_workspace_service_account":  KnownGroupKind(groupOrganization, "WorkspaceServiceAccount"),

	"anthropic_beta_claude_tag_bundle_target":   KnownGroupKind(groupClaudeTag, "BundleTarget"),
	"anthropic_beta_claude_tag_slack_channel":   KnownGroupKind(groupClaudeTag, "SlackChannel"),
	"anthropic_beta_claude_tag_slack_workspace": KnownGroupKind(groupClaudeTag, "SlackWorkspace"),
}
