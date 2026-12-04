# provider-tpl

A scaffold for a new [Crossplane](https://crossplane.io/) provider generated
with [Upjet](https://github.com/crossplane/upjet). It mirrors the layout, CI,
Renovate configuration and dependency set of Upbound's current Upjet providers
(it was cut from `provider-upjet-nebius`), with every provider-specific part
reduced to a placeholder.

What it gives you, before any resource is configured:

- a buildable provider binary with both the cluster-scoped and the namespaced
  `ProviderConfig` APIs, their controllers, conversion webhooks, SafeStart,
  the Secret-cache switch and the `ReconciliationPolicy` wiring,
- the in-process Terraform plugin wiring for both plugin libraries
  (terraform-plugin-sdk/v2 and terraform-plugin-framework), with no terraform
  CLI in the runtime image,
- the `make generate` pipeline (schema scrape, docs scrape, upjet generator,
  controller-gen, angryjet) proven against a placeholder Terraform provider,
- CI (lint, check-diff, unit tests, local deploy, example lint, CRD diff),
  the `/test-examples` e2e workflow, package publishing and tagging workflows,
  and the fleet Renovate configuration.

## Usage

1. Clone this directory to `provider-upjet-<name>`, start a fresh history and
   re-add the `build` submodule at the commit this scaffold pins
   (`git submodule status` here shows it):

   ```console
   git clone <provider-tpl> provider-upjet-acme
   cd provider-upjet-acme
   rm -rf .git build && git init -b main
   git submodule add https://github.com/crossplane/build build
   git -C build checkout <build commit pinned by provider-tpl>
   git add -A && git commit -s -m "chore: bootstrap from provider-tpl"
   ```

   Do not clone with `--recurse-submodules` and then delete `.git`: the
   submodule's `.git` file points into the deleted directory and
   `git submodule add` fails with `'build' already exists and is not a valid
   git repo`.

2. Rename every placeholder:

   ```console
   PROVIDER_NAME_LOWER=acme PROVIDER_NAME_NORMAL=Acme ./hack/prepare.sh
   ```

   `ORGANIZATION_NAME` (default `upbound`) and `CRD_ROOT_GROUP` (default
   `upbound.io`) can be set the same way. The script prints the remaining
   manual steps; in short: point the `TERRAFORM_PROVIDER_*` variables in the
   `Makefile` at the upstream provider, return its constructor(s) from
   `config/terraform_provider.go`, map the credentials in
   `internal/clients/<name>.go`, then add resources.

3. Verify:

   ```console
   make generate
   make reviewable
   ```

## Layout

See [CLAUDE.md](CLAUDE.md) for the directory layout, the generation pipeline
and the steps to add a resource. The same conventions apply after the rename.

## Placeholder names

| Placeholder | Where | Becomes |
|---|---|---|
| `template` | `PROVIDER_NAME`, `resourcePrefix`, CRD categories, identifiers | `<name>` |
| `Template` | Go doc comments, CLI description | `<Name>` |
| `provider-template` | module path, package name, image name | `provider-<name>` |
| `provider-upjet-template` | repository name | `provider-upjet-<name>` |
| `template.upbound.io`, `template.m.upbound.io` | API root groups | `<name>.<root>`, `<name>.m.<root>` |
| `hashicorp/null` | `TERRAFORM_PROVIDER_*` in the `Makefile` | the upstream Terraform provider (manual) |
