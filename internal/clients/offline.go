// SPDX-FileCopyrightText: 2026 Upbound Inc. <https://upbound.io>
//
// SPDX-License-Identifier: Apache-2.0

package clients

import (
	"context"
	"net/http"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/upjet/v2/pkg/diffserver"
	"github.com/crossplane/upjet/v2/pkg/terraform"

	namespacedv1beta1 "github.com/upbound/provider-anthropic/apis/namespaced/v1beta1"
)

const (
	// offlineAPIKey stands in for the credentials of a ProviderConfig. It is
	// never sent: the offline transport refuses every request.
	offlineAPIKey = "sk-ant-offline-diff-server-placeholder" //nolint:gosec // a placeholder, never sent

	// organizationUnchecked turns the organization check of the Terraform
	// provider off. The check is a request to the API.
	organizationUnchecked = "unchecked"

	errResolveProviderConfig    = "cannot resolve provider config"
	errFmtOfflineRequestBlocked = "the offline diff server blocked an outbound request (%s %s): computing this diff requires calling the Anthropic API, which is not possible offline"
)

// OfflineTerraformSetupBuilder returns a Terraform setup that configures the
// Anthropic Terraform provider without credentials. Use it in the diff server
// only, together with EnableOfflineHTTPTransport.
//
// The ProviderConfig is still resolved, so a plan fails for a resource whose
// ProviderConfig is missing the way a reconcile does. Of its settings only
// baseURL and betas are kept. Its credentials Secret and its profile are never
// read, and the organization and workspace checks are off, because each of
// them is a request to the API.
func OfflineTerraformSetupBuilder(fwProvider fwprovider.Provider) terraform.SetupFn {
	return func(ctx context.Context, c client.Client, mg resource.Managed) (terraform.Setup, error) {
		pcSpec, err := resolveProviderConfig(ctx, c, mg)
		if err != nil {
			return terraform.Setup{}, errors.Wrap(err, errResolveProviderConfig)
		}
		cfg, err := buildConfiguration(credentials{APIKey: offlineAPIKey}, namespacedv1beta1.AnthropicSettings{
			OrganizationID: organizationUnchecked,
			BaseURL:        pcSpec.BaseURL,
			Betas:          pcSpec.Betas,
		})
		if err != nil {
			return terraform.Setup{}, err
		}
		return terraform.Setup{
			Configuration:     cfg,
			FrameworkProvider: fwProvider,
		}, nil
	}
}

// EnableOfflineHTTPTransport makes every request through http.DefaultTransport
// fail, for the rest of the process. The Anthropic Terraform provider builds
// its API client on http.DefaultTransport when it is configured, and has no
// option for another transport, so this is what keeps a plan that needs the
// API from reaching it with whatever credentials the host has.
//
// Call it in a process that only serves diffs, before the first plan. A
// process that reconciles must never call it.
func EnableOfflineHTTPTransport() {
	http.DefaultTransport = offlineTransport{}
}

type offlineTransport struct{}

func (offlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, diffserver.NewDiffComputationNotSupportedError(errors.Errorf(errFmtOfflineRequestBlocked, req.Method, req.URL.Host+req.URL.Path))
}
