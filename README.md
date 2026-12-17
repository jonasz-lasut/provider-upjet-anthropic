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
| `organization` | `ComplianceSettings`, `ExternalKey`, `FederationIssuer`, `FederationRule`, `FederationRuleWorkspace`, `OrganizationWebhook`, `RBACGroup`, `RBACGroupMember`, `ServiceAccount`, `SpendLimit`, `TelemetryDestination`, `Workspace`, `WorkspaceMember`, `WorkspaceServiceAccount` |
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
| `Workspace`, `WorkspaceMember`, `ExternalKey`, `ComplianceSettings`, `SpendLimit` with an `organization` or `workspace` scope | An Admin API key |
| `ServiceAccount`, `WorkspaceServiceAccount`, `FederationIssuer`, `FederationRule`, `FederationRuleWorkspace`, `TelemetryDestination`, `Tunnel`, `TunnelCertificate` | A workload identity federation profile |
| `OrganizationWebhook` | A workload identity federation profile whose token is tied to the default workspace |
| `RBACGroup`, `RBACGroupMember`, `SpendLimit` with a `user` scope, `claudetag` | An Enterprise Admin API key with the feature's scopes |

### Workload identity federation

A provider configuration with `spec.profile` and `credentials.source: None`
authenticates with a federation profile instead of a key. The profile is the
file `configs/<profile>.json` in the directory that `ANTHROPIC_CONFIG_DIR`
names in the provider pod. [`cluster/test/setup.sh`](cluster/test/setup.sh)
shows one way to provide it: a ConfigMap with the profile, a projected
ServiceAccount token the profile points at, and a writable directory for the
access token the SDK caches.

The organization has to trust the cluster first. That takes a federation issuer
for the cluster's OIDC issuer, with inline keys from
`kubectl get --raw /openid/v1/jwks` when Anthropic can't reach the cluster, and
a federation rule whose subject matches the provider's ServiceAccount
(`system:serviceaccount:<namespace>:provider-anthropic-*`) and whose audience
is the one of the projected token. A rule with the `org:admin` scope, which the
service account and federation kinds, `TelemetryDestination` and
`OrganizationWebhook` need, can only be created in the Claude Console, under
Workload identity.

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
- Anthropic enables organization webhooks for each organization. Until it
  has, an `OrganizationWebhook` fails with 404. The signing secret of a
  webhook isn't an attribute: after the create and after every replacement,
  regenerate it with
  `POST /v1/organizations/webhooks/<id>/regenerate_signing_secret`, where
  `<id>` is `status.atProvider.id`, and store the value the API returns.
  Deliveries can start before that, and the receiver can't verify them yet.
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

`make local-deploy` and `make e2e` create the kind cluster with a
ServiceAccount signing keypair kept in the gitignored `cluster/local/pki/` and
generated on first use. The cluster's OIDC issuer and keys are then the same
after `make controlplane.down`, so a federation issuer registered for them
keeps working. The private key can mint tokens the organization trusts: don't
share it.

### Planning changes offline

`provider internal diff-server` serves Upjet's plan service over gRPC. It
computes the change between two versions of a managed resource from the
manifests in the request, without a cluster and without calling the Anthropic
API:

```console
go run ./cmd/provider internal diff-server --network unix --address /tmp/diff.sock
```

The tests in `cmd/provider/diffserver_test.go` plan the manifests in
`cmd/provider/testdata/observed/` against themselves. Each one is a resource as
the provider left it once it was Ready and Synced, so a plan that changes it is
a diff the provider would apply on every reconcile. To cover another kind, save
`kubectl get <kind> <name> -o yaml` of a settled resource there, without the
fields the API server adds and with example IDs.

See [CLAUDE.md](CLAUDE.md) for the repository layout and the steps to add a
resource.

## Reporting issues

Open an [issue](https://github.com/upbound/provider-upjet-anthropic/issues) for
bug reports, feature requests, or questions.
