# provider-anthropic - Architecture

A Crossplane provider for Anthropic, built with [Upjet](https://github.com/crossplane/upjet)
on top of the Anthropic Terraform provider. Upjet ingests the Terraform
provider's schema and docs and code-generates Crossplane CRDs and controllers.

This document describes only the project's structure and conventions so an agent
can quickly find the files and configuration involved in common tasks
(especially **adding a new resource**). It is not a usage guide.

## Key facts

- **Provider name:** `anthropic` (Makefile `PROVIDER_NAME`). Module path:
  `github.com/upbound/provider-anthropic`.
- **Upstream TF provider:** `anthropics/terraform-provider-anthropic`, pinned in
  the `Makefile` (`TERRAFORM_PROVIDER_SOURCE`, `TERRAFORM_PROVIDER_REPO`,
  `TERRAFORM_PROVIDER_VERSION`, `TERRAFORM_PROVIDER_SHA`). Its Go module is
  linked into the binary and driven in-process; there is no terraform binary or
  provider mirror in the runtime image.
- **`xpprovider/` and the shim:** the upstream constructor lives in an
  `internal` package. `make provider-source` clones the pinned tag into the
  gitignored `xpprovider/terraform-provider-anthropic/`, checks that the tag
  still points at `TERRAFORM_PROVIDER_SHA`, and copies `hack/xpshim.go.tmpl` in
  as the `xpshim` package, which re-exports the constructor. `go.mod` replaces
  the upstream module with that directory. Nothing compiles until it has run;
  the build, generate, lint, test and module targets depend on it. To bump the
  upstream provider, change the version and the SHA together.
- **`internal/upstream`:** wraps the upstream provider for the way upjet drives
  it. It answers a read of the placeholder identifier with "not found" without
  calling the API (the API answers a malformed ID with 400, not 404), and it
  configures the provider once per distinct configuration instead of once per
  reconcile. `config/terraform_provider.go` returns the wrapped provider.
- **One plugin library:** every upstream resource is implemented with
  terraform-plugin-framework, so all of them are listed in
  `terraformPluginFrameworkExternalNameConfigs` (`config/external_name.go`) and
  `terraformPluginSDKExternalNameConfigs` is empty.
- **Not generated:** the `anthropic_beta_*` twins of generally available
  resources (`skill`, `rbac_group`, `rbac_group_member`,
  `telemetry_destination`), and the three
  `anthropic_beta_bedrock_*` resources. The latter need another `platform`,
  which upstream records in Terraform private state; upjet doesn't keep private
  state, so every read after the create would be refused. For the same reason
  the ProviderConfig doesn't expose `platform`.
- **Dual scope:** every resource is generated twice: once **cluster-scoped**
  (group suffix `.upbound.io`) and once **namespaced** (group suffix
  `.m.upbound.io`). Configuration is mirrored under `config/cluster/` and
  `config/namespaced/`.

## Directory layout

```
config/                       Upjet provider configuration (hand-written): the heart of resource setup
  terraform_provider.go       sdkProvider() / frameworkProvider(): the upstream provider constructors
  external_name.go            SDK and framework external-name maps: TF resource -> external-name strategy
  groups.go                   GroupMap: TF resource -> (ShortGroup, Kind), one entry per resource
  write_only.go               Write-only secrets: SecretRef in spec, digest-derived version in status
  late_init.go                Arguments late initialization must skip
  <group>/config.go           Per-group AddResourceConfigurator calls: cross-resource references live here
  provider.go                 GetProvider() (cluster); embeds schema.json + provider-metadata.yaml
  provider_namespaced.go      GetProviderNamespaced()
  generated.lst               JSON array of TF resource names with a generated CRD (kept in sync by codegen)
  schema.json                 Scraped TF provider schema (generated; input to codegen)
  provider-metadata.yaml      Scraped TF docs: per-resource examples + argument docs (input to codegen)
  templates/controller.go.tmpl  Controller source rendered per resource; adds the ReconciliationPolicy wiring
  cluster/
    provider.go               init(): registers each group's Configure into ProviderConfiguration
    configuration.go          Configurator registry type + global ProviderConfiguration var
  namespaced/                 Mirror of cluster/ for the namespaced provider

apis/                         Go API types. Hand-written: {cluster,namespaced}/v1beta1 (ProviderConfig)
  cluster/<group>/<version>/  Generated zz_<resource>_types.go, zz_<resource>_terraformed.go, zz_generated.*.go
  namespaced/<group>/<version>/ (mirror)

internal/
  controller/{cluster,namespaced}/<group>/<resource>/   Generated controllers (one dir per resource)
  controller/{cluster,namespaced}/providerconfig/       Hand-written ProviderConfig controllers
  controller/{cluster,namespaced}/zz_setup.go           Generated controller registration
  clients/                    TerraformSetupBuilder: ProviderConfig -> credentials -> provider configuration;
                              offline.go: the same without credentials or network, for the diff server
  upstream/                   Wrapper around the upstream provider (placeholder read guard, Configure cache)
  features/                   Feature flags

cmd/
  generator/main.go           Codegen entrypoint (run by `make generate`)
  provider/main.go            Hand-written provider binary entrypoint: `start` (default) and `internal diff-server`
  provider/testdata/observed/ Settled managed resources the diff tests plan against themselves

hack/                         boilerplate.go.txt (license header injected into generated code),
                              xpshim.go.tmpl (package injected into the extracted upstream module)
xpprovider/                   Extracted upstream provider source (gitignored; `make provider-source`)
package/crds/                 Generated CRD YAML (one file per resource per scope)
examples/                     Hand-curated examples (the source of truth shipped to users / used by uptest)
examples-generated/           Codegen output from provider-metadata.yaml examples (copy into examples/, then edit)
cluster/test/setup.sh         Creates the provider configurations before an uptest run
cluster/local/kind.yaml       Kind config that mounts the persistent ServiceAccount signing keypair
cluster/local/pki/            That keypair (gitignored; generated by `make kind.up`)
.work/                        Scratch: terraform workdir, schema generation
```

## Generation pipeline (`make generate`)

1. `generate.init` runs `$(TERRAFORM_PROVIDER_SCHEMA)`: installs terraform 1.5.7,
   `terraform providers schema -json`, writes `config/schema.json`.
2. `provider-source` extracts the upstream provider at the pinned tag into
   `xpprovider/`, which is also where the docs are read from
   (`$(XPPROVIDER_DIR)/$(TERRAFORM_DOCS_PATH)`).
3. `apis/generate.go` scrapes the docs into `config/provider-metadata.yaml`,
   runs `cmd/generator` (which loads `GetProvider` + `GetProviderNamespaced`,
   applies the config in `config/`, and writes `apis/`, `internal/controller/`,
   `package/crds/` and `examples-generated/`), then controller-gen and angryjet.

A resource only gets an `examples-generated/` file if it has an `examples:`
block in `provider-metadata.yaml`; otherwise build the example from the CRD schema.

## Resource-configuration knobs (where to edit when adding a resource)

Adding a TF resource requires touching, in order:

1. **`config/external_name.go`**: add to
   `terraformPluginFrameworkExternalNameConfigs`. The map drives both the
   external-name behavior and the upjet include list (only listed resources are
   generated). Use `identifierFromAPI()` when the API assigns the `id`, which is
   the case for almost every resource: the external name is the API ID
   (`agent_...`, `wrkspc_...`). Use `config.ParameterAsIdentifier("id")` when the
   user supplies the ID, and `organizationSingleton()` for a resource an
   organization has exactly one of.

2. **`config/groups.go`**: add an entry to `GroupMap` for **every** resource.
   The groups are `managedagents`, `organization` and `claudetag`. Never derive
   a group from the `beta_` prefix: upstream drops it when an API becomes
   generally available, and a kind must not move to another group then. When a
   resource has both a GA and a `beta_` variant, generate only the GA one.

3. **`config/<group>/config.go`**: add an `AddResourceConfigurator` block
   **only if the resource has ID references to other resources**. The same
   `Configure` function is registered for both scopes in
   `config/cluster/provider.go` and `config/namespaced/provider.go`. Each
   reference:
   ```go
   r.References["<dotted_snake_case_tf_path>"] = config.Reference{TerraformName: "anthropic_<target>"}
   ```
   No extractor is needed: the default one resolves to the external name of the
   target, which is its API ID. Reference keys are the **dotted snake_case
   Terraform attribute paths** (e.g. `vault_id`, `agent.agent.id`). Do **not**
   use `[*]` for list elements: Upjet silently drops such references.

After editing config, run `make generate`, then curate `examples/`.

## Naming and convention reference

- **Group/Kind**: `<group>.anthropic.upbound.io` (cluster) and
  `<group>.anthropic.m.upbound.io` (namespaced). Managed resources are
  `v1alpha1` (set by `ExternalNameConfigurations`); the ProviderConfig types are
  `v1beta1`.
- **Examples**: `examples/<scope>/<group>/<version>/<kind-lowercase>.yaml`.
  Cross-resource fields use `<field>Selector.matchLabels` against
  `testing.upbound.io/example-name`, whose value is the file's
  `meta.upbound.io/example-id` with `/` replaced by `-` (e.g.
  `managedagents-v1alpha1-vaultcredential`) so files applied together never
  cross-select. Two resources of the same kind in one file link by
  `<field>Ref.name` instead of a selector. A managed resource that sets
  `spec.forProvider.name` uses the same value as its `metadata.name`, except
  where the API keeps names unique across archived objects (service accounts,
  federation issuers and rules): those use `${Rand.RFC1123Subdomain}` so that
  repeated E2E runs don't collide. Keep the cluster and namespaced variant of
  an example identical apart from scope.
- **Example gotchas**: set `deletionProtection: false` on every kind that has
  the field, or the delete step fails (upstream defaults it to `true`). Single
  nested attributes are objects, not one-element lists, whatever
  `examples-generated/` shows. `inputSchema` and inline JWKS `keys` are JSON
  documents in a string.
- **Late initialization**: `config/late_init.go` excludes every argument that
  can hold an object without attributes (`execution_identity.service_account`
  of an agent). upjet's late initializer leaves the parent of such an object in
  the spec as `{}`, the provider plans to unset the object, and the resource
  updates on every reconcile. The exclusions are generated into
  `zz_*_terraformed.go` (`resource.WithNameFilter`), so run `make generate`
  after a change. An argument that late-initializes to `{}` for another reason
  needs an entry of its own in `r.LateInitializer.IgnoredFields`: always the
  whole top-level argument, never a nested field.
- **Credentials**: the ProviderConfig secret holds `{"api_key": "..."}` or
  `{"auth_token": "..."}`. `spec.organizationID` is required; `workspaceID`,
  `baseURL`, `betas` and `profile` are optional. `internal/clients/anthropic.go`
  maps all of it onto the Terraform provider configuration block and insists on
  exactly one credential, so the provider never falls back to `ANTHROPIC_*`
  variables of its own environment. upjet drops configuration keys the provider
  schema doesn't have; `internal/clients/upstream_test.go` catches a renamed
  upstream argument.
- **Write-only attributes**: `config/write_only.go` exposes an upstream
  `<name>_wo` argument as `<name>SecretRef` and moves `<name>_wo_version` to
  status as `<name>Version`. Upstream resends a write-only value only when its
  version changes, so the provider derives the version from a digest of the
  resolved secret: users never set it. The renames back to the Terraform names
  happen at runtime (configuration injector for the secret, Terraform
  conversion for the version). `writeOnlyVersionInputs` adds attributes to a
  digest when the API drops the secret on their change (`endpoint_url` for
  telemetry destination headers). `config/write_only_upstream_test.go` fails
  when an upstream bump adds a write-only attribute this doesn't cover.

## Offline diffs

`provider internal diff-server --network unix --address <socket>` serves
upjet's `PlanService` (`upjet.diff.v1alpha1.PlanService/Plan`). A request holds
the desired resource, the actual one and the objects it reads (provider
configuration, Secrets); the answer is the plan, computed from
`status.atProvider` with no cluster and no API call.
`clients.OfflineTerraformSetupBuilder` configures the Terraform provider with a
placeholder key and `organization_id = "unchecked"`, and
`clients.EnableOfflineHTTPTransport` replaces `http.DefaultTransport`, which is
what the upstream client is built on, with one that refuses every request.

`cmd/provider/diffserver_test.go` is where to reproduce and pin a diff:

- `TestObservedResourcesAreUpToDate` plans every manifest in
  `cmd/provider/testdata/observed/` against itself, with the diff server and
  with the `Observe` of the reconciler (twice, so late initialization is
  replayed). A resource that loops on updates in a cluster fails here once its
  manifest is added: save `kubectl get <kind> <name> -o yaml`, drop the fields
  the API server adds, and replace the IDs with example ones. Documents after
  the first one in a file are what the resource reads, such as its Secret.
- `TestDiffServerPlan` plans changes to those manifests: update, replace, a
  rotated write-only secret.
- `TestExamplesPlanAsCreate` plans every example as a create.

Two things the diff server can't show. It names fields after the Terraform
attribute, so a rotated write-only secret appears as `...tokenWoVersion`, not
`tokenSecretRef`. And it doesn't report a plan that only unsets an object
without attributes, which the reconciler does act on: that is why the observed
test asks both.

## E2E testing

`make uptest` / `make e2e` drive examples through a live control plane.
`cluster/test/setup.sh` creates the provider configurations the examples
reference, each as a ProviderConfig and a ClusterProviderConfig, when its
credentials are set: `default` (`UPTEST_CLOUD_CREDENTIALS`, a workspace API
key), `admin` (`UPTEST_ADMIN_CREDENTIALS`, an Admin API key),
`enterprise-admin` (`UPTEST_ENTERPRISE_ADMIN_CREDENTIALS`) and
`admin-federation` (`UPTEST_FEDERATION_CREDENTIALS`, a JSON object with
`organization_id`, `federation_rule_id` and optionally `service_account_id` and
`audience`, from which the script builds a workload identity federation profile
and mounts it into the provider pod). `UPTEST_ORGANIZATION_ID` is the
organization the key-based configurations check against. `UPTEST_DATASOURCE_PATH`
points at a YAML file with `anthropic_user_id: user_...` for the examples that
need an existing user. Examples that can't run unattended carry
`upjet.upbound.io/manual-intervention`.

`controlplane.up` depends on `kind.up`, which creates the kind cluster from
`cluster/local/kind.yaml` with the signing keypair in `cluster/local/pki/`.
The `admin-federation` examples rely on it: the organization trusts the
cluster's issuer through keys registered once in the Console, and a cluster
created any other way signs with a new key that the organization doesn't know.
Never commit or print `cluster/local/pki/sa.key`.
On a pull request, a maintainer comment `/test-examples="examples/cluster/<group>/v1alpha1/<kind>.yaml"`
runs the same flow in CI. The workflow takes each `UPTEST_*` variable from the
repository secret of the same name, writes the `UPTEST_DATASOURCE` secret to
the data source file, and restores `cluster/local/pki/sa.key` from the
`KIND_SA_KEY` secret before it creates the cluster.
