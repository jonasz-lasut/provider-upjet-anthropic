// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package namespaced

import (
	"github.com/upbound/provider-anthropic/config/claudetag"
	"github.com/upbound/provider-anthropic/config/managedagents"
	"github.com/upbound/provider-anthropic/config/organization"
)

// The resource configuration does not depend on the scope, so both scopes
// register the same Configure function of every API group package. Keep this
// list identical in config/cluster/provider.go and config/namespaced/provider.go.
func init() {
	ProviderConfiguration.AddConfig(claudetag.Configure)
	ProviderConfiguration.AddConfig(managedagents.Configure)
	ProviderConfiguration.AddConfig(organization.Configure)
}
