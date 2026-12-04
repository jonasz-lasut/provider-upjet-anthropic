// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

// Package upstream adapts the Anthropic Terraform provider, which upjet runs
// in-process, to the way a Crossplane provider drives it.
//
// Terraform configures a provider once per run and reads a resource only when
// its state holds a real identifier. upjet configures the provider on every
// reconcile and reads a resource before it exists. The wrappers in this package
// close both gaps without touching the upstream code:
//
//   - the provider keeps the result of a successful Configure for every distinct
//     provider configuration, so reconciles share one API client per
//     ProviderConfig instead of building, and verifying, a new one each time;
//   - every resource answers "not found" to a read of PlaceholderID, the
//     identifier upjet gives a resource that has not been created yet, without
//     asking the API.
package upstream
