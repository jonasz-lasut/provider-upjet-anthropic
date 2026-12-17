# ====================================================================================
# Setup Project

PROVIDER_NAME := anthropic
PROJECT_NAME ?= provider-$(PROVIDER_NAME)
PROJECT_REPO ?= github.com/upbound/$(PROJECT_NAME)

export TERRAFORM_VERSION ?= 1.5.7

# Do not allow a version of terraform greater than 1.5.x, due to versions 1.6+ being
# licensed under BSL, which is not permitted.
TERRAFORM_VERSION_VALID := $(shell [ "$(TERRAFORM_VERSION)" = "`printf "$(TERRAFORM_VERSION)\n1.6" | sort -V | head -n1`" ] && echo 1 || echo 0)

# The upstream Terraform provider whose schema and docs feed the code generator
# and whose source is linked into the provider binary (see provider-source).
export TERRAFORM_PROVIDER_SOURCE ?= anthropics/anthropic
export TERRAFORM_PROVIDER_REPO ?= https://github.com/anthropics/terraform-provider-anthropic
export TERRAFORM_PROVIDER_VERSION ?= 0.3.0
# Commit the v$(TERRAFORM_PROVIDER_VERSION) tag points at. provider-source
# refuses a checkout whose HEAD differs, so a moved tag cannot change the code
# linked into the binary. Update it together with TERRAFORM_PROVIDER_VERSION.
export TERRAFORM_PROVIDER_SHA ?= b1d48c6343d1224efe8725cd350a14c9c25b4de5
export TERRAFORM_DOCS_PATH ?= docs/resources
export PROVIDER_NAME

PLATFORMS ?= linux_amd64 linux_arm64

export PROJECT_NAME := $(PROJECT_NAME)

# -include will silently skip missing files, which allows us
# to load those files with a target in the Makefile. If only
# "include" was used, the make command would fail and refuse
# to run a target until the include commands succeeded.
-include build/makelib/common.mk

# ====================================================================================
# Setup Output

-include build/makelib/output.mk

# ====================================================================================
# Setup Go

# Set a sane default so that the nprocs calculation below is less noisy on the initial
# loading of this file
NPROCS ?= 1

# each of our test suites starts a kube-apiserver and running many test suites in
# parallel can lead to high CPU utilization. by default we reduce the parallelism
# to half the number of CPU cores.
GO_TEST_PARALLEL := $(shell echo $$(( $(NPROCS) / 2 )))

GO_REQUIRED_VERSION ?= 1.26
GOLANGCILINT_VERSION ?= 2.16.0
GO_STATIC_PACKAGES = $(GO_PROJECT)/cmd/provider $(GO_PROJECT)/cmd/generator
GO_LDFLAGS += -X $(GO_PROJECT)/internal/version.Version=$(VERSION)
GO_SUBDIRS += cmd internal apis generate config

-include build/makelib/golang.mk

# ====================================================================================
# Setup Kubernetes tools

KIND_VERSION = v0.33.0
UPTEST_VERSION = v2.2.0
CRDDIFF_VERSION = v0.12.1
CROSSPLANE_CLI_VERSION = v2.5.1
# for e2e testing
CROSSPLANE_VERSION = 2.5.0
KUBECTL_VALIDATE_VERSION ?= v0.0.4
-include build/makelib/k8s_tools.mk

# ====================================================================================
# Setup Images

REGISTRY_ORGS ?= xpkg.upbound.io/upbound
IMAGES = $(PROJECT_NAME)
BATCH_PLATFORMS ?= linux_amd64,linux_arm64
export BATCH_PLATFORMS := $(BATCH_PLATFORMS)

-include build/makelib/imagelight.mk

# ====================================================================================
# Setup XPKG

XPKG_REG_ORGS ?= xpkg.upbound.io/upbound
# NOTE(hasheddan): skip promoting on xpkg.upbound.io as channel tags are
# inferred.
XPKG_REG_ORGS_NO_PROMOTE ?= xpkg.upbound.io/upbound
XPKGS = $(PROJECT_NAME)

export XPKG_REG_ORGS := $(XPKG_REG_ORGS)
export XPKG_REG_ORGS_NO_PROMOTE := $(XPKG_REG_ORGS_NO_PROMOTE)

-include build/makelib/xpkg.mk

# NOTE(hasheddan): we force image building to happen prior to xpkg build so that
# we ensure image is present in daemon.
xpkg.build.$(PROJECT_NAME): do.build.images

# ====================================================================================
# Fallthrough

# run `make help` to see the targets and options

# We want submodules to be set up the first time `make` is run.
# We manage the build/ folder and its Makefiles as a submodule.
# The first time `make` is run, the includes of build/*.mk files will
# all fail, and this target will be run. The next time, the default as defined
# by the includes will be run instead.
fallthrough: submodules
	@echo Initial setup complete. Running make again . . .
	@make

# NOTE(hasheddan): we ensure up is installed prior to running platform-specific
# build steps in parallel to avoid encountering an installation race condition.
build.init: $(CROSSPLANE_CLI) check-terraform-version provider-source

# ====================================================================================
# Setup Terraform for fetching provider schema
TERRAFORM := $(TOOLS_HOST_DIR)/terraform-$(TERRAFORM_VERSION)
TERRAFORM_WORKDIR := $(WORK_DIR)/terraform
TERRAFORM_PROVIDER_SCHEMA := config/schema.json

check-terraform-version:
ifneq ($(TERRAFORM_VERSION_VALID),1)
	$(error invalid TERRAFORM_VERSION $(TERRAFORM_VERSION), must be less than 1.6.0 since that version introduced a not permitted BSL license))
endif

$(TERRAFORM): check-terraform-version
	@$(INFO) installing terraform $(HOSTOS)-$(HOSTARCH)
	@mkdir -p $(TOOLS_HOST_DIR)/tmp-terraform
	@curl -fsSL https://releases.hashicorp.com/terraform/$(TERRAFORM_VERSION)/terraform_$(TERRAFORM_VERSION)_$(SAFEHOST_PLATFORM).zip -o $(TOOLS_HOST_DIR)/tmp-terraform/terraform.zip
	@unzip $(TOOLS_HOST_DIR)/tmp-terraform/terraform.zip -d $(TOOLS_HOST_DIR)/tmp-terraform
	@mv $(TOOLS_HOST_DIR)/tmp-terraform/terraform $(TERRAFORM)
	@rm -fr $(TOOLS_HOST_DIR)/tmp-terraform
	@$(OK) installing terraform $(HOSTOS)-$(HOSTARCH)

$(TERRAFORM_PROVIDER_SCHEMA): $(TERRAFORM)
	@$(INFO) generating provider schema for $(TERRAFORM_PROVIDER_SOURCE) $(TERRAFORM_PROVIDER_VERSION)
	@mkdir -p $(TERRAFORM_WORKDIR)
	@echo '{"terraform":[{"required_providers":[{"provider":{"source":"'"$(TERRAFORM_PROVIDER_SOURCE)"'","version":"'"$(TERRAFORM_PROVIDER_VERSION)"'"}}],"required_version":"'"$(TERRAFORM_VERSION)"'"}]}' > $(TERRAFORM_WORKDIR)/main.tf.json
	@$(TERRAFORM) -chdir=$(TERRAFORM_WORKDIR) init -upgrade > $(TERRAFORM_WORKDIR)/terraform-logs.txt 2>&1
	@$(TERRAFORM) -chdir=$(TERRAFORM_WORKDIR) providers schema -json=true > $(TERRAFORM_PROVIDER_SCHEMA) 2>> $(TERRAFORM_WORKDIR)/terraform-logs.txt
	@$(OK) generating provider schema for $(TERRAFORM_PROVIDER_SOURCE) $(TERRAFORM_PROVIDER_VERSION)

# ====================================================================================
# Anthropic Terraform provider source for the in-process (no-fork) runtime.
#
# The Anthropic provider keeps its constructor in the module's internal
# package, which another module cannot import. provider-source extracts the
# module source at the pinned release tag into xpprovider/, and injects an
# xpshim package that re-exports the constructor: the package lives inside the
# module root, which makes the internal import legal. go.mod replaces the
# upstream module with this directory.
#
# xpprovider/ is gitignored, so a fresh checkout must run `make provider-source`
# before the Go tree compiles; the build, generate, lint, test and module
# targets all depend on it. The extraction is repeated whenever the pinned
# version or commit changes. The shim is copied on every run so that an edited
# hack/xpshim.go.tmpl reaches an existing checkout (Go's build cache keys on
# content, so an unchanged copy costs nothing).
#
# The extracted tree is also where the code generator reads the provider docs
# from ($(TERRAFORM_DOCS_PATH)), so docs and linked code are always the same
# version.
export XPPROVIDER_DIR := xpprovider/terraform-provider-$(PROVIDER_NAME)
XPPROVIDER_PIN := $(TERRAFORM_PROVIDER_VERSION) $(TERRAFORM_PROVIDER_SHA)
XPPROVIDER_PIN_FILE := $(XPPROVIDER_DIR)/.xpprovider-pin

provider-source:
	@if [ "$$(cat "$(XPPROVIDER_PIN_FILE)" 2>/dev/null)" != "$(XPPROVIDER_PIN)" ]; then \
		$(INFO) extracting Anthropic Terraform provider source v$(TERRAFORM_PROVIDER_VERSION); \
		rm -rf "$(XPPROVIDER_DIR)"; \
		git clone -c advice.detachedHead=false --quiet --depth 1 --branch "v$(TERRAFORM_PROVIDER_VERSION)" "$(TERRAFORM_PROVIDER_REPO)" "$(XPPROVIDER_DIR)" || $(FAIL); \
		head="$$(git -C "$(XPPROVIDER_DIR)" rev-parse HEAD)"; \
		if [ "$$head" != "$(TERRAFORM_PROVIDER_SHA)" ]; then \
			rm -rf "$(XPPROVIDER_DIR)"; \
			$(ERR) tag v$(TERRAFORM_PROVIDER_VERSION) points at $$head, not at the pinned $(TERRAFORM_PROVIDER_SHA); \
			exit 1; \
		fi; \
		rm -rf "$(XPPROVIDER_DIR)/.git"; \
		echo "$(XPPROVIDER_PIN)" > "$(XPPROVIDER_PIN_FILE)"; \
		$(OK) extracting Anthropic Terraform provider source v$(TERRAFORM_PROVIDER_VERSION); \
	fi
	@mkdir -p "$(XPPROVIDER_DIR)/xpshim"
	@cp hack/xpshim.go.tmpl "$(XPPROVIDER_DIR)/xpshim/xpshim.go"

provider-source-clean:
	@rm -rf "$(XPPROVIDER_DIR)"

generate.init: $(TERRAFORM_PROVIDER_SCHEMA) provider-source
lint.init: provider-source
test.init: provider-source
go.modules.download go.modules.check: provider-source
clean: provider-source-clean

.PHONY: $(TERRAFORM_PROVIDER_SCHEMA) check-terraform-version provider-source provider-source-clean
# ====================================================================================
# Targets

# NOTE: the build submodule currently overrides XDG_CACHE_HOME in order to
# force the Helm 3 to use the .work/helm directory. This causes Go on Linux
# machines to use that directory as the build cache as well. We should adjust
# this behavior in the build submodule because it is also causing Linux users
# to duplicate their build cache, but for now we just make it easier to identify
# its location in CI so that we cache between builds.
go.cachedir:
	@go env GOCACHE

# Generate a coverage report for cobertura applying exclusions on
# - generated file
cobertura:
	@cat $(GO_TEST_OUTPUT)/coverage.txt | \
		grep -v zz_ | \
		$(GOCOVER_COBERTURA) > $(GO_TEST_OUTPUT)/cobertura-coverage.xml

# Update the submodules, such as the common build scripts.
submodules:
	@git submodule sync
	@git submodule update --init --recursive

# This is for running out-of-cluster locally, and is for convenience. Running
# this make target will print out the command which was used. For more control,
# try running the binary directly with different arguments.
run: go.build
	@$(INFO) Running Crossplane locally out-of-cluster . . .
	@# To see other arguments that can be provided, run the command with --help instead
	UPBOUND_CONTEXT="local" $(GO_OUT_DIR)/provider --debug

# ====================================================================================
# End to End Testing
CROSSPLANE_NAMESPACE = upbound-system
-include build/makelib/local.xpkg.mk
-include build/makelib/controlplane.mk

# The Kind cluster signs ServiceAccount tokens with a keypair kept outside the
# cluster, so its OIDC issuer and JWKS are the same after every recreation and
# an Anthropic federation issuer registered once keeps trusting the provider
# (see "Workload identity federation" in the README). The private key can mint
# tokens the organization trusts: it's gitignored.
KIND_SA_KEY_DIR ?= cluster/local/pki
KIND_CONFIG_TEMPLATE ?= cluster/local/kind.yaml

$(KIND_SA_KEY_DIR)/sa.key:
	@$(INFO) generating the Kind ServiceAccount signing key in $(KIND_SA_KEY_DIR)
	@mkdir -p $(KIND_SA_KEY_DIR)
	@openssl genrsa -out $@ 2048 2>/dev/null
	@chmod 600 $@
	@$(OK) generating the Kind ServiceAccount signing key in $(KIND_SA_KEY_DIR)

$(KIND_SA_KEY_DIR)/sa.pub: $(KIND_SA_KEY_DIR)/sa.key
	@openssl rsa -in $< -pubout -out $@ 2>/dev/null

# Runs before the controlplane.up of the build submodule, which creates a
# cluster only when none exists and so only installs Crossplane.
kind.up: $(KIND) $(KIND_SA_KEY_DIR)/sa.pub
	@$(KIND) get kubeconfig --name $(KIND_CLUSTER_NAME) >/dev/null 2>&1 || { \
		$(INFO) creating Kind cluster $(KIND_CLUSTER_NAME) with the persistent signing keypair; \
		mkdir -p $(WORK_DIR); \
		sed "s|__PKI_DIR__|$(abspath $(KIND_SA_KEY_DIR))|g" $(KIND_CONFIG_TEMPLATE) > $(WORK_DIR)/kind.yaml; \
		$(KIND) create cluster --name=$(KIND_CLUSTER_NAME) --config $(WORK_DIR)/kind.yaml; \
	}

controlplane.up: kind.up

# This target requires the following environment variables to be set:
# - UPTEST_EXAMPLE_LIST, a comma-separated list of examples to test
# - UPTEST_ORGANIZATION_ID (optional), UUID of the organization the credentials must belong to
# - UPTEST_CLOUD_CREDENTIALS (optional), {"api_key": "..."} with the API key of a workspace
# - UPTEST_ADMIN_CREDENTIALS (optional), {"api_key": "..."} with an Admin API key
# - UPTEST_ENTERPRISE_ADMIN_CREDENTIALS (optional), {"api_key": "..."} with an Enterprise Admin API key
# - UPTEST_FEDERATION_CREDENTIALS (optional), {"organization_id": "...", "federation_rule_id": "fdrl_..."}, see cluster/test/setup.sh
# - UPTEST_DATASOURCE_PATH (optional), see https://github.com/crossplane/uptest#injecting-dynamic-values-and-datasource
uptest: $(UPTEST) $(KUBECTL) $(CHAINSAW) $(CROSSPLANE_CLI)
	@$(INFO) running automated tests
	@KUBECTL=$(KUBECTL) CHAINSAW=$(CHAINSAW) CROSSPLANE_CLI=$(CROSSPLANE_CLI) CROSSPLANE_NAMESPACE=$(CROSSPLANE_NAMESPACE) $(UPTEST) e2e "${UPTEST_EXAMPLE_LIST}" --data-source="${UPTEST_DATASOURCE_PATH}" --setup-script=cluster/test/setup.sh --default-conditions="Test" || $(FAIL)
	@$(OK) running automated tests

build-$(PROJECT_NAME): do.build.images

XPKG_SKIP_DEP_RESOLUTION := true

local-deploy: build controlplane.up $(YQ)
	$(MAKE) local.xpkg.deploy.provider.$(PROJECT_NAME) DRC_FILE="./examples/deploymentruntimeconfig.yaml" && \
	$(INFO) running locally built provider && \
	$(KUBECTL) wait provider.pkg $(PROJECT_NAME) --for condition=Healthy --timeout 5m && \
	$(KUBECTL) -n upbound-system wait --for=condition=Available deployment --all --timeout=5m && \
	$(OK) running locally built provider

e2e: local-deploy uptest

crddiff:
	@$(INFO) Checking breaking CRD schema changes
	@for crd in $${MODIFIED_CRD_LIST}; do \
		if ! git cat-file -e "$${GITHUB_BASE_REF}:$${crd}" 2>/dev/null; then \
			echo "CRD $${crd} does not exist in the $${GITHUB_BASE_REF} branch. Skipping..." ; \
			continue ; \
		fi ; \
		echo "Checking $${crd} for breaking API changes..." ; \
		changes_detected=$$(go run github.com/upbound/uptest/cmd/crddiff@$(CRDDIFF_VERSION) revision --enable-upjet-extensions <(git cat-file -p "$${GITHUB_BASE_REF}:$${crd}") "$${crd}" 2>&1) ; \
		if [[ $$? != 0 ]] ; then \
			printf "\033[31m"; echo "Breaking change detected!"; printf "\033[0m" ; \
			echo "$${changes_detected}" ; \
			echo ; \
		fi ; \
	done
	@$(OK) Checking breaking CRD schema changes

schema-version-diff:
	@$(INFO) Checking for native state schema version changes
	@export PREV_PROVIDER_VERSION=$$(git cat-file -p "${GITHUB_BASE_REF}:Makefile" | sed -nr 's/^export[[:space:]]*TERRAFORM_PROVIDER_VERSION[[:space:]]*[\?:]?=[[:space:]]*(.+)/\1/p'); \
	echo Detected previous Terraform provider version: $${PREV_PROVIDER_VERSION}; \
	echo Current Terraform provider version: $${TERRAFORM_PROVIDER_VERSION}; \
	mkdir -p $(WORK_DIR); \
	git cat-file -p "$${GITHUB_BASE_REF}:config/schema.json" > "$(WORK_DIR)/schema.json.$${PREV_PROVIDER_VERSION}"; \
	./scripts/version_diff.py config/generated.lst "$(WORK_DIR)/schema.json.$${PREV_PROVIDER_VERSION}" config/schema.json
	@$(OK) Checking for native state schema version changes

KUBECTL_VALIDATE := $(TOOLS_HOST_DIR)/kubectl-validate-$(KUBECTL_VALIDATE_VERSION)

$(KUBECTL_VALIDATE):
	@$(INFO) installing kubectl-validate $(KUBECTL_VALIDATE_VERSION)
	@mkdir -p $(TOOLS_HOST_DIR)
	@GOBIN=$(abspath $(TOOLS_HOST_DIR)) go install sigs.k8s.io/kubectl-validate@$(KUBECTL_VALIDATE_VERSION)
	@mv $(TOOLS_HOST_DIR)/kubectl-validate $@
	@$(OK) installed kubectl-validate $(KUBECTL_VALIDATE_VERSION)

# example-lint validates example manifests against CRD schemas using kubectl-validate.
# Key implementation details:
#   - Operates on a tmpdir copy so source files are never mutated.
#   - Replaces uptest placeholders (e.g. ${Rand.RFC1123Subdomain}) with a valid
#     value; kubectl-validate rejects those tokens as malformed field values.
#   - Keeps only the YAML files whose apiVersion: line matches this provider's
#     API groups, which covers both the cluster-scoped (<name>.upbound.io) and
#     namespaced (<name>.m.upbound.io) variants. Anchoring prevents false
#     positives from description fields or comments that mention other providers.
#   - Captures absolute paths for the binary and CRDs before cd-ing into tmpdir, and runs
#     kubectl-validate from there so error output shows short relative paths.
#   - Iterates one scope/API group directory at a time so failures are reported per group.
example-lint: $(KUBECTL_VALIDATE)
	@$(INFO) linting example manifests; \
	failed=0; \
	tmpdir=$$(mktemp -d); \
	crdsdir=$$(pwd)/package/crds; \
	kv=$$(realpath "$(KUBECTL_VALIDATE)"); \
	cp -r examples/. "$$tmpdir/"; \
	find "$$tmpdir" -name "*.yaml" | xargs perl -pi -e 's/\$$\{Rand\.[^}]*\}/uptest/g'; \
	find "$$tmpdir" -name "*.yaml" | while read f; do grep -q '^apiVersion:.*$(PROVIDER_NAME).*upbound\.io' "$$f" || rm -f "$$f"; done; \
	for dir in examples/cluster/*/ examples/namespaced/*/; do \
		group=$${dir#examples/}; group=$${group%/}; \
		[ -d "$$tmpdir/$$group" ] || continue; \
		$(INFO) linting $$dir; \
		(cd "$$tmpdir" && "$$kv" "$$group" --local-crds "$$crdsdir") && $(OK) linted $$dir || { $(WARN) failed to lint $$dir; failed=1; }; \
	done; \
	rm -rf "$$tmpdir"; \
	[ "$$failed" -eq 0 ] && $(OK) linted example manifests || $(FAIL)

.PHONY: cobertura submodules fallthrough run crds.clean schema-version-diff example-lint kind.up

# ====================================================================================
# Special Targets

define CROSSPLANE_MAKE_HELP
Crossplane Targets:
    cobertura             Generate a coverage report for cobertura applying exclusions on generated files.
    submodules            Update the submodules, such as the common build scripts.
    run                   Run crossplane locally, out-of-cluster. Useful for development.

endef
# The reason CROSSPLANE_MAKE_HELP is used instead of CROSSPLANE_HELP is because the crossplane
# binary will try to use CROSSPLANE_HELP if it is set, and this is for something different.
export CROSSPLANE_MAKE_HELP

crossplane.help:
	@echo "$$CROSSPLANE_MAKE_HELP"

help-special: crossplane.help

go.mod.cachedir:
	@go env GOMODCACHE

go.lint.analysiskey-interval:
	@# cache is invalidated at least every 7 days
	@echo -n golangci-lint.cache-$$(( $$(date +%s) / (7 * 86400) ))-

go.lint.analysiskey:
	@echo $$(make go.lint.analysiskey-interval)$$(sha1sum go.sum | cut -d' ' -f1)

.PHONY: crossplane.help help-special go.mod.cachedir go.lint.analysiskey-interval go.lint.analysiskey

# TODO(negz): Update CI to use these targets.
vendor: modules.download
vendor.check: modules.check
