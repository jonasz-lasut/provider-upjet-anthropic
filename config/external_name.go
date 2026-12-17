// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"sort"

	"github.com/crossplane/upjet/v2/pkg/config"

	"github.com/upbound/provider-anthropic/internal/upstream"
)

// terraformPluginSDKExternalNameConfigs contains the external name
// configuration of every resource the upstream provider implements with
// terraform-plugin-sdk/v2, keyed by Terraform resource name. Listing a
// resource here is what makes the generator emit it, with the in-process SDK
// client; its provider meta is configured in internal/clients.
var terraformPluginSDKExternalNameConfigs = map[string]config.ExternalName{}

// terraformPluginFrameworkExternalNameConfigs is the same registry for the
// resources the upstream provider implements with terraform-plugin-framework,
// which is all of them. A resource must appear in at most one of the two maps.
//
// Not generated, on purpose:
//   - anthropic_beta_skill, anthropic_beta_rbac_group,
//     anthropic_beta_rbac_group_member and
//     anthropic_beta_telemetry_destination are the beta twins of resources
//     that are generally available. Only the generally available one is
//     generated.
//   - anthropic_beta_workspace manages the same workspaces as
//     anthropic_workspace, with inference_data_privacy on top, which attaches
//     an anthropic_beta_external_storage. Only anthropic_workspace is
//     generated, so the storage is attached outside the provider.
//   - anthropic_beta_bedrock_agent, anthropic_beta_bedrock_memory_store and
//     anthropic_beta_bedrock_memory need `platform = "bedrock"`. The upstream
//     provider records the platform of a resource in Terraform private state,
//     which upjet does not keep, so every read after the create would be
//     refused.
//   - anthropic_beta_organization_webhook is left out until it can be tested
//     end to end. Anthropic turns organization webhook endpoints on for each
//     organization, and the API answers 404 until then.
var terraformPluginFrameworkExternalNameConfigs = map[string]config.ExternalName{
	// Claude Managed Agents.
	"anthropic_beta_agent":              identifierFromAPI(),
	"anthropic_beta_deployment":         identifierFromAPI(),
	"anthropic_beta_environment":        identifierFromAPI(),
	"anthropic_beta_memory":             identifierFromAPI(),
	"anthropic_beta_memory_store":       identifierFromAPI(),
	"anthropic_beta_tunnel":             identifierFromAPI(),
	"anthropic_beta_tunnel_certificate": identifierFromAPI(),
	"anthropic_beta_vault":              identifierFromAPI(),
	"anthropic_beta_vault_credential":   identifierFromAPI(),
	"anthropic_skill":                   identifierFromAPI(),

	// Organization (Admin API).
	"anthropic_beta_external_storage":     identifierFromAPI(),
	"anthropic_beta_spend_limit":          identifierFromAPI(),
	"anthropic_compliance_settings":       organizationSingleton(),
	"anthropic_external_key":              identifierFromAPI(),
	"anthropic_federation_issuer":         identifierFromAPI(),
	"anthropic_federation_rule":           identifierFromAPI(),
	"anthropic_federation_rule_workspace": identifierFromAPI(),
	"anthropic_rbac_group":                identifierFromAPI(),
	"anthropic_rbac_group_member":         identifierFromAPI(),
	"anthropic_service_account":           identifierFromAPI(),
	"anthropic_telemetry_destination":     identifierFromAPI(),
	"anthropic_workspace":                 identifierFromAPI(),
	"anthropic_workspace_member":          identifierFromAPI(),
	"anthropic_workspace_service_account": identifierFromAPI(),

	// Claude Tag.
	"anthropic_beta_claude_tag_bundle_target": identifierFromAPI(),
	"anthropic_beta_claude_tag_slack_channel": identifierFromAPI(),
	// The identifier is the Slack workspace ID, which the user supplies: the
	// resource configures a workspace that is already connected.
	"anthropic_beta_claude_tag_slack_workspace": config.ParameterAsIdentifier("id"),
}

// identifierFromAPI is the external name configuration of a resource whose
// identifier the Anthropic API assigns on create: the external name is the
// computed "id" attribute. Until the resource exists, its state carries
// upstream.PlaceholderID, which internal/upstream answers with "not found"
// without calling the API.
func identifierFromAPI() config.ExternalName {
	return config.FrameworkResourceWithComputedIdentifier("id", upstream.PlaceholderID)
}

// singletonExternalName is the external name of a resource an organization
// has exactly one of.
const singletonExternalName = "organization"

// organizationSingleton is the external name configuration of a resource that
// exists once per organization and has no identifier attribute.
func organizationSingleton() config.ExternalName {
	return config.ExternalName{
		SetIdentifierArgumentFn: config.NopSetIdentifierArgument,
		GetExternalNameFn:       func(map[string]any) (string, error) { return singletonExternalName, nil },
		GetIDFn:                 config.ExternalNameAsID,
		DisableNameInitializer:  true,
	}
}

// ExternalNameConfigurations applies all external name configs listed in the
// tables terraformPluginSDKExternalNameConfigs and
// terraformPluginFrameworkExternalNameConfigs and sets the version of those
// resources to v1alpha1.
func ExternalNameConfigurations() config.ResourceOption {
	return func(r *config.Resource) {
		e, configured := terraformPluginFrameworkExternalNameConfigs[r.Name]
		if !configured {
			e, configured = terraformPluginSDKExternalNameConfigs[r.Name]
		}
		if !configured {
			return
		}
		r.ExternalName = e
		r.Version = versionV1Alpha1
	}
}

// terraformPluginSDKResourceList returns the list of resources generated with
// the terraform-plugin-sdk/v2 client, anchored for the include-list regex.
func terraformPluginSDKResourceList() []string {
	return resourceList(terraformPluginSDKExternalNameConfigs)
}

// terraformPluginFrameworkResourceList returns the list of resources
// generated with the terraform-plugin-framework client, anchored for the
// include-list regex.
func terraformPluginFrameworkResourceList() []string {
	return resourceList(terraformPluginFrameworkExternalNameConfigs)
}

func resourceList(t map[string]config.ExternalName) []string {
	l := make([]string, 0, len(t))
	for name := range t {
		// $ is added to match the exact string since the format is regex.
		l = append(l, name+"$")
	}
	sort.Strings(l)
	return l
}
