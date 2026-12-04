// SPDX-FileCopyrightText: 2026 The Crossplane Authors <https://crossplane.io>
//
// SPDX-License-Identifier: CC0-1.0

package config

import (
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The upstream Terraform provider is linked into this binary and driven
// in-process by upjet: there is no terraform CLI at runtime. Return the
// upstream constructors from the two functions below. An upstream provider
// written against only one of the two plugin libraries leaves the other
// function returning nil.
//
// Both functions are called once per scope (cluster and namespaced), so each
// call must return a fresh provider instance.

// sdkProvider returns the upstream terraform-plugin-sdk/v2 provider,
// for example `return upstream.Provider()`.
func sdkProvider() *schema.Provider { //nolint:unparam // scaffold placeholder until the upstream provider is wired in
	return nil
}

// frameworkProvider returns the upstream terraform-plugin-framework provider,
// for example `return upstream.New()()`.
func frameworkProvider() fwprovider.Provider { //nolint:unparam // scaffold placeholder until the upstream provider is wired in
	return nil
}
