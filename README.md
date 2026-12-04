# provider-anthropic

`provider-anthropic` is a [Crossplane](https://crossplane.io/) provider for the
Anthropic platform. It's built with [Upjet](https://github.com/crossplane/upjet)
on top of the
[Anthropic Terraform provider](https://github.com/anthropics/terraform-provider-anthropic),
which runs inside the provider process: no Terraform CLI is involved.

Every resource exists in two scopes: cluster-scoped (`*.anthropic.upbound.io`)
and namespaced (`*.anthropic.m.upbound.io`).

| API group | Kinds |
| --- | --- |
| `managedagents` | `Agent`, `Deployment`, `Environment`, `MemoryStore`, `MemoryStoreMemory`, `Skill`, `Tunnel`, `TunnelCertificate`, `Vault`, `VaultCredential` |
| `organization` | `ComplianceSettings`, `ExternalKey`, `FederationIssuer`, `FederationRule`, `FederationRuleWorkspace`, `RBACGroup`, `RBACGroupMember`, `ServiceAccount`, `SpendLimit`, `TelemetryDestination`, `Webhook`, `Workspace`, `WorkspaceMember`, `WorkspaceServiceAccount` |
| `claudetag` | `BundleTarget`, `SlackChannel`, `SlackWorkspace` |

A group names a product area, never the maturity of an API, so a kind keeps its
group when Anthropic promotes its API out of beta.

## Getting started

Install the provider with [`examples/install.yaml`](examples/install.yaml),
then create a credentials Secret and a provider configuration as in
[`examples/cluster/providerconfig/`](examples/cluster/providerconfig/) or
[`examples/namespaced/providerconfig/`](examples/namespaced/providerconfig/).

The Secret contains a JSON object with exactly one of `api_key` and
`auth_token`. The provider configuration names the organization the
credentials must belong to:

```yaml
apiVersion: anthropic.m.upbound.io/v1beta1
kind: ClusterProviderConfig
metadata:
  name: default
spec:
  credentials:
    source: Secret
    secretRef:
      name: example-creds
      namespace: upbound-system
      key: credentials
  organizationID: 00000000-0000-0000-0000-000000000000
```

`organizationID` is the organization's UUID from the Claude Console settings.
The provider refuses to reconcile when the credentials belong to another
organization. `unchecked` turns the check off. `workspaceID`, `baseURL` and
`betas` are optional.

Which credential a resource needs depends on its API:

| Resources | Credential |
| --- | --- |
| `managedagents`, except tunnels | An API key of the workspace |
| `Workspace`, `WorkspaceMember`, `ExternalKey`, `TelemetryDestination`, `Webhook` | An Admin API key |
| `ServiceAccount`, `WorkspaceServiceAccount`, `FederationIssuer`, `FederationRule`, `FederationRuleWorkspace`, `Tunnel`, `TunnelCertificate` | A workload identity federation profile |
| `RBACGroup`, `RBACGroupMember`, `claudetag` | An Enterprise Admin API key with the feature's scopes |

### Workload identity federation

A provider configuration with `spec.profile` and `credentials.source: None`
authenticates with a federation profile instead of a key. The profile is the
file `configs/<profile>.json` in the directory that `ANTHROPIC_CONFIG_DIR`
names in the provider pod. [`cluster/test/setup.sh`](cluster/test/setup.sh)
shows one way to provide it: a ConfigMap with the profile, a projected
ServiceAccount token the profile points at, and a writable directory for the
access token the SDK caches.

## Behavior to know about

- `deletionProtection` defaults to `true` on the kinds that have it, and the
  provider then refuses to delete the external resource. Set it to `false`
  before you delete the managed resource.
- The API never returns some secrets, such as the token of a `VaultCredential`
  or the headers of a `TelemetryDestination`, so the provider can't compare
  them with what you set. It sends such a secret when you create the resource
  and again whenever the value in the referenced Secret changes. The matching
  `...Version` field in `status.atProvider` is a number derived from a digest
  of the value last sent. A change made outside the provider isn't detected.
- Only the default `anthropic` platform is supported. The Amazon Bedrock
  resources of the Terraform provider aren't generated, because the Terraform
  provider records a resource's platform in Terraform private state, which
  Upjet doesn't keep.

## Developing

```console
make submodules      # once after cloning
make provider-source # extract the pinned Terraform provider into xpprovider/
make generate        # regenerate APIs, controllers, CRDs and examples
make reviewable      # generate, lint and test; run before opening a pull request
make example-lint    # validate examples/ against the CRDs
make e2e             # deploy to a kind cluster and run the Uptest end-to-end tests
```

The Terraform provider keeps its constructor in an `internal` package.
`make provider-source` clones the release pinned in the `Makefile` into the
gitignored `xpprovider/` directory and adds a small package that re-exports the
constructor; `go.mod` replaces the upstream module with that directory. Every
target that compiles Go runs it first.

See [CLAUDE.md](CLAUDE.md) for the repository layout and the steps to add a
resource.

## Reporting issues

Open an [issue](https://github.com/upbound/provider-upjet-anthropic/issues) for
bug reports, feature requests, or questions.
