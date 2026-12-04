#!/usr/bin/env bash
# Turns the pristine scaffold into provider-<name>. Run it once from the
# repository root, right after copying the scaffold and before any other
# change. Every value can be passed through the environment instead of the
# prompt, e.g.:
#
#   PROVIDER_NAME_LOWER=acme PROVIDER_NAME_NORMAL=Acme ./hack/prepare.sh
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

: "${PROVIDER_NAME_LOWER:=$(read -r -p "Lower case provider name (ex. github): " v; echo -n "${v}")}"
: "${PROVIDER_NAME_NORMAL:=$(read -r -p "Normal case provider name (ex. GitHub): " v; echo -n "${v}")}"
: "${ORGANIZATION_NAME:=upbound}"
: "${CRD_ROOT_GROUP:=upbound.io}"

if [[ ! "${PROVIDER_NAME_LOWER}" =~ ^[a-z][a-z0-9]*$ ]]; then
  echo "PROVIDER_NAME_LOWER must match ^[a-z][a-z0-9]*$ (it becomes a Go identifier, a DNS label and a file name)" >&2
  exit 1
fi
if [[ "${PROVIDER_NAME_LOWER}" == "template" ]]; then
  echo "PROVIDER_NAME_LOWER must differ from the placeholder name" >&2
  exit 1
fi

# Files that are generated, third party, or rewritten below are left alone.
files() {
  find . -type f \
    -not -path './.git/*' \
    -not -path './build/*' \
    -not -path './.work/*' \
    -not -path './.cache/*' \
    -not -path './_output/*' \
    -not -path './examples-generated/*' \
    -not -name 'go.sum' \
    -not -name 'LICENSE' \
    -not -name 'README.md' \
    -not -name 'schema.json' \
    -not -name 'provider-metadata.yaml' \
    -not -name 'generated.lst' \
    -not -name 'prepare.sh' \
    -print0
}

replace() {
  # $1 perl regex, $2 replacement; applied to every file from files()
  files | xargs -0 perl -pi -e "s#${1}#${2}#g"
}

# Longest, most specific tokens first so that shorter ones never see them.
replace "${ORGANIZATION_NAME}/provider-upjet-template" "${ORGANIZATION_NAME}/provider-upjet-${PROVIDER_NAME_LOWER}"
replace "upbound/provider-upjet-template" "${ORGANIZATION_NAME}/provider-upjet-${PROVIDER_NAME_LOWER}"
replace "upbound/provider-template" "${ORGANIZATION_NAME}/provider-${PROVIDER_NAME_LOWER}"
replace "provider-upjet-template" "provider-upjet-${PROVIDER_NAME_LOWER}"
replace "provider-template" "provider-${PROVIDER_NAME_LOWER}"
replace "template\\.m\\.upbound\\.io" "${PROVIDER_NAME_LOWER}.m.${CRD_ROOT_GROUP}"
replace "template\\.upbound\\.io" "${PROVIDER_NAME_LOWER}.${CRD_ROOT_GROUP}"
# Bare placeholder words. The lookarounds treat "_" as a boundary so that
# "template_instance" is renamed, while "templates", "ControllerTemplate" and
# "datasourceTemplate" are not. A YAML key "template:" is left alone too: it is
# the pod template of examples/deploymentruntimeconfig.yaml, not a placeholder.
replace '(?<![A-Za-z0-9])template(?![A-Za-z0-9:])' "${PROVIDER_NAME_LOWER}"
replace '(?<![A-Za-z0-9])Template(?![A-Za-z0-9])' "${PROVIDER_NAME_NORMAL}"

move() {
  if git ls-files --error-unmatch "$1" >/dev/null 2>&1; then
    git mv "$1" "$2"
  else
    mv "$1" "$2"
  fi
}
move internal/clients/template.go "internal/clients/${PROVIDER_NAME_LOWER}.go"
move internal/clients/template_test.go "internal/clients/${PROVIDER_NAME_LOWER}_test.go"
move cluster/images/provider-template "cluster/images/provider-${PROVIDER_NAME_LOWER}"
for crd in package/crds/template.*.yaml; do
  [ -e "$crd" ] || continue
  new="$(basename "$crd")"
  new="${new/#template./${PROVIDER_NAME_LOWER}.}"
  new="${new/upbound.io_/${CRD_ROOT_GROUP}_}"
  move "$crd" "package/crds/${new}"
done

cat > README.md <<README
# provider-${PROVIDER_NAME_LOWER}

\`provider-${PROVIDER_NAME_LOWER}\` is a [Crossplane](https://crossplane.io/) provider for
${PROVIDER_NAME_NORMAL}, built with [Upjet](https://github.com/crossplane/upjet) on top of
the ${PROVIDER_NAME_NORMAL} Terraform provider.

Every resource is available in two flavors: cluster-scoped
(\`*.${PROVIDER_NAME_LOWER}.${CRD_ROOT_GROUP}\`) and namespaced
(\`*.${PROVIDER_NAME_LOWER}.m.${CRD_ROOT_GROUP}\`).

## Getting started

Install the provider with [\`examples/install.yaml\`](examples/install.yaml),
create a credentials Secret and a ProviderConfig as shown in
[\`examples/cluster/providerconfig/\`](examples/cluster/providerconfig/) or
[\`examples/namespaced/providerconfig/\`](examples/namespaced/providerconfig/),
then apply any example under \`examples/\`.

## Developing

\`\`\`console
make generate   # regenerate APIs, controllers, CRDs and examples from the Terraform provider
make reviewable # generate, lint and test; run before opening a pull request
make run        # run the provider out-of-cluster against the current kubeconfig
make e2e        # deploy to a kind cluster and run the uptest end-to-end tests
\`\`\`

See [CLAUDE.md](CLAUDE.md) for the repository layout and the steps to add a resource.

## Reporting issues

Please open an [issue](https://github.com/${ORGANIZATION_NAME}/provider-upjet-${PROVIDER_NAME_LOWER}/issues)
for bug reports, feature requests, or questions.
README

cat <<NEXT

Renamed the scaffold to provider-${PROVIDER_NAME_LOWER} (module github.com/${ORGANIZATION_NAME}/provider-${PROVIDER_NAME_LOWER}, API groups ${PROVIDER_NAME_LOWER}.${CRD_ROOT_GROUP} and ${PROVIDER_NAME_LOWER}.m.${CRD_ROOT_GROUP}).

Next steps:
  1. Makefile: set TERRAFORM_PROVIDER_SOURCE, TERRAFORM_PROVIDER_REPO and
     TERRAFORM_PROVIDER_VERSION to the upstream Terraform provider.
  2. go get the upstream provider module and return its constructor(s) from
     config/terraform_provider.go.
  3. internal/clients/${PROVIDER_NAME_LOWER}.go: map the credentials JSON onto the
     provider configuration block and validate the required keys; keep the
     ProviderConfig example secrets in examples/*/providerconfig/ in sync.
  4. Add resources: config/external_name.go, config/groups.go and a
     config/{cluster,namespaced}/<group>/config.go per API group, then
     \`make generate\`.
  5. Replace extensions/icons/icon.svg, review package/crossplane.yaml,
     OWNERS.md and CODEOWNERS, and update the registry organizations in the
     Makefile if the package is not published under xpkg.upbound.io/upbound.
  6. Delete hack/prepare.sh, then run \`make reviewable\`.
NEXT
