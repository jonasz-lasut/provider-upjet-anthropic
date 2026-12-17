// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/crossplane/upjet/v2/pkg/controller"

	bundletarget "github.com/upbound/provider-anthropic/internal/controller/namespaced/claudetag/bundletarget"
	slackchannel "github.com/upbound/provider-anthropic/internal/controller/namespaced/claudetag/slackchannel"
	slackworkspace "github.com/upbound/provider-anthropic/internal/controller/namespaced/claudetag/slackworkspace"
	agent "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/agent"
	deployment "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/deployment"
	environment "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/environment"
	memorystore "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/memorystore"
	memorystorememory "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/memorystorememory"
	skill "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/skill"
	tunnel "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/tunnel"
	tunnelcertificate "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/tunnelcertificate"
	vault "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/vault"
	vaultcredential "github.com/upbound/provider-anthropic/internal/controller/namespaced/managedagents/vaultcredential"
	compliancesettings "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/compliancesettings"
	externalkey "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/externalkey"
	federationissuer "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/federationissuer"
	federationrule "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/federationrule"
	federationruleworkspace "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/federationruleworkspace"
	organizationwebhook "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/organizationwebhook"
	rbacgroup "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/rbacgroup"
	rbacgroupmember "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/rbacgroupmember"
	serviceaccount "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/serviceaccount"
	spendlimit "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/spendlimit"
	telemetrydestination "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/telemetrydestination"
	workspace "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/workspace"
	workspacemember "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/workspacemember"
	workspaceserviceaccount "github.com/upbound/provider-anthropic/internal/controller/namespaced/organization/workspaceserviceaccount"
	providerconfig "github.com/upbound/provider-anthropic/internal/controller/namespaced/providerconfig"
)

// Setup creates all controllers with the supplied logger and adds them to
// the supplied manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	for _, setup := range []func(ctrl.Manager, controller.Options) error{
		bundletarget.Setup,
		slackchannel.Setup,
		slackworkspace.Setup,
		agent.Setup,
		deployment.Setup,
		environment.Setup,
		memorystore.Setup,
		memorystorememory.Setup,
		skill.Setup,
		tunnel.Setup,
		tunnelcertificate.Setup,
		vault.Setup,
		vaultcredential.Setup,
		compliancesettings.Setup,
		externalkey.Setup,
		federationissuer.Setup,
		federationrule.Setup,
		federationruleworkspace.Setup,
		organizationwebhook.Setup,
		rbacgroup.Setup,
		rbacgroupmember.Setup,
		serviceaccount.Setup,
		spendlimit.Setup,
		telemetrydestination.Setup,
		workspace.Setup,
		workspacemember.Setup,
		workspaceserviceaccount.Setup,
		providerconfig.Setup,
	} {
		if err := setup(mgr, o); err != nil {
			return err
		}
	}
	return nil
}

// SetupGated creates all controllers with the supplied logger and adds them to
// the supplied manager gated.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	for _, setup := range []func(ctrl.Manager, controller.Options) error{
		bundletarget.SetupGated,
		slackchannel.SetupGated,
		slackworkspace.SetupGated,
		agent.SetupGated,
		deployment.SetupGated,
		environment.SetupGated,
		memorystore.SetupGated,
		memorystorememory.SetupGated,
		skill.SetupGated,
		tunnel.SetupGated,
		tunnelcertificate.SetupGated,
		vault.SetupGated,
		vaultcredential.SetupGated,
		compliancesettings.SetupGated,
		externalkey.SetupGated,
		federationissuer.SetupGated,
		federationrule.SetupGated,
		federationruleworkspace.SetupGated,
		organizationwebhook.SetupGated,
		rbacgroup.SetupGated,
		rbacgroupmember.SetupGated,
		serviceaccount.SetupGated,
		spendlimit.SetupGated,
		telemetrydestination.SetupGated,
		workspace.SetupGated,
		workspacemember.SetupGated,
		workspaceserviceaccount.SetupGated,
		providerconfig.SetupGated,
	} {
		if err := setup(mgr, o); err != nil {
			return err
		}
	}
	return nil
}

// SetupWebhookWithManager registers conversion webhooks for all resource kinds in the group.
func SetupWebhookWithManager(mgr ctrl.Manager) error {
	for _, setup := range []func(ctrl.Manager) error{
		bundletarget.SetupWebhookWithManager,
		slackchannel.SetupWebhookWithManager,
		slackworkspace.SetupWebhookWithManager,
		agent.SetupWebhookWithManager,
		deployment.SetupWebhookWithManager,
		environment.SetupWebhookWithManager,
		memorystore.SetupWebhookWithManager,
		memorystorememory.SetupWebhookWithManager,
		skill.SetupWebhookWithManager,
		tunnel.SetupWebhookWithManager,
		tunnelcertificate.SetupWebhookWithManager,
		vault.SetupWebhookWithManager,
		vaultcredential.SetupWebhookWithManager,
		compliancesettings.SetupWebhookWithManager,
		externalkey.SetupWebhookWithManager,
		federationissuer.SetupWebhookWithManager,
		federationrule.SetupWebhookWithManager,
		federationruleworkspace.SetupWebhookWithManager,
		organizationwebhook.SetupWebhookWithManager,
		rbacgroup.SetupWebhookWithManager,
		rbacgroupmember.SetupWebhookWithManager,
		serviceaccount.SetupWebhookWithManager,
		spendlimit.SetupWebhookWithManager,
		telemetrydestination.SetupWebhookWithManager,
		workspace.SetupWebhookWithManager,
		workspacemember.SetupWebhookWithManager,
		workspaceserviceaccount.SetupWebhookWithManager,
		providerconfig.SetupWebhookWithManager,
	} {
		if err := setup(mgr); err != nil {
			return err
		}
	}
	return nil
}
