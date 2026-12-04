// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package upstream

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/anthropics/terraform-provider-anthropic/xpshim"
)

// configurationIdleTTL is how long a configured provider is kept after its last
// use. A configuration in use is never dropped: see configuredProvider.
const configurationIdleTTL = time.Hour

// NewProvider returns a new instance of the Anthropic Terraform provider,
// wrapped for use by upjet.
func NewProvider() provider.Provider {
	return Wrap(xpshim.GetProvider())
}

// Wrap adapts a terraform-plugin-framework provider for use by upjet. See the
// package documentation for what the wrapper changes.
func Wrap(p provider.Provider) provider.Provider {
	return &wrappedProvider{
		Provider:   p,
		configured: map[configurationDigest]*configuredProvider{},
		now:        time.Now,
	}
}

type wrappedProvider struct {
	provider.Provider

	mu         sync.Mutex
	configured map[configurationDigest]*configuredProvider
	now        func() time.Time
}

// A configuredProvider is the outcome of a successful Configure for one
// provider configuration. It lives for as long as the configuration is in use.
// That matters for workload identity federation: the API client exchanges a
// projected ServiceAccount token whose jti claim Anthropic accepts once, so a
// second client built from the same token file would be refused.
type configuredProvider struct {
	mu       sync.Mutex
	response *provider.ConfigureResponse
	lastUsed time.Time
}

var _ provider.ProviderWithConfigValidators = (*wrappedProvider)(nil)

// ConfigValidators forwards the validators of the wrapped provider, which an
// embedded provider.Provider would hide.
func (w *wrappedProvider) ConfigValidators(ctx context.Context) []provider.ConfigValidator {
	if p, ok := w.Provider.(provider.ProviderWithConfigValidators); ok {
		return p.ConfigValidators(ctx)
	}
	return nil
}

// Resources returns the resources of the wrapped provider, each answering "not
// found" to a read of PlaceholderID.
func (w *wrappedProvider) Resources(ctx context.Context) []func() resource.Resource {
	constructors := w.Provider.Resources(ctx)
	guarded := make([]func() resource.Resource, len(constructors))
	for i, newResource := range constructors {
		guarded[i] = func() resource.Resource { return &placeholderGuard{Resource: newResource()} }
	}
	return guarded
}

// Configure configures the wrapped provider once per distinct configuration
// and answers every later request for that configuration with the first
// outcome. A failed Configure is not kept, so the next reconcile tries again.
// Concurrent requests for one configuration wait for a single Configure.
func (w *wrappedProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	key, ok := configurationKey(ctx, req)
	if !ok {
		w.Provider.Configure(ctx, req, resp)
		return
	}

	c := w.configuredFor(key)
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.response == nil {
		w.Provider.Configure(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			return
		}
		kept := *resp
		kept.Diagnostics = nil
		c.response = &kept
		return
	}
	diags := resp.Diagnostics
	*resp = *c.response
	resp.Diagnostics = diags
}

// configuredFor returns the entry of a configuration, creating it if needed,
// and drops the entries that have not been used for configurationIdleTTL.
func (w *wrappedProvider) configuredFor(key configurationDigest) *configuredProvider {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	for k, c := range w.configured {
		if k != key && now.Sub(c.lastUsed) > configurationIdleTTL {
			delete(w.configured, k)
		}
	}
	c, ok := w.configured[key]
	if !ok {
		c = &configuredProvider{}
		w.configured[key] = c
	}
	c.lastUsed = now
	return c
}

// A configurationDigest identifies a provider configuration by a digest of its
// encoded value, so that no credential is kept as a map key.
type configurationDigest [sha256.Size]byte

func configurationKey(ctx context.Context, req provider.ConfigureRequest) (configurationDigest, bool) {
	if req.Config.Schema == nil {
		return configurationDigest{}, false
	}
	encoded, err := tfprotov6.NewDynamicValue(req.Config.Schema.Type().TerraformType(ctx), req.Config.Raw)
	if err != nil {
		return configurationDigest{}, false
	}
	return sha256.Sum256(append([]byte(req.TerraformVersion+"\x00"), encoded.MsgPack...)), true
}
