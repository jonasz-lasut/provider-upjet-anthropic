// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package config

import (
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/upbound/provider-anthropic/internal/upstream"
)

// The Anthropic Terraform provider is linked into this binary and driven
// in-process by upjet: there is no terraform CLI at runtime. Its constructor
// lives in the upstream module's internal package, so it is reached through
// the xpshim package that `make provider-source` injects into the extracted
// module under xpprovider/ (see hack/xpshim.go.tmpl). internal/upstream wraps
// the provider for the way upjet drives it.
//
// Both functions are called once per scope (cluster and namespaced), so each
// call must return a fresh provider instance.

// sdkProvider returns nil: the Anthropic provider has no
// terraform-plugin-sdk/v2 resources.
func sdkProvider() *schema.Provider {
	return nil
}

// frameworkProvider returns the upstream terraform-plugin-framework provider.
func frameworkProvider() fwprovider.Provider {
	return upstream.NewProvider()
}
