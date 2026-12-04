#!/usr/bin/env bash
set -aeuo pipefail

# Creates the provider configurations the examples reference. Each one is
# created in both scopes: a ProviderConfig for the cluster-scoped resources and
# a ClusterProviderConfig for the namespaced ones. A configuration is created
# only when its credentials are set.
#
#   UPTEST_ORGANIZATION_ID                organization UUID that every configuration checks its
#                                         credentials against (default: unchecked, no check)
#   UPTEST_CLOUD_CREDENTIALS              {"api_key": "<API key of a workspace>"}    -> default
#   UPTEST_ADMIN_CREDENTIALS              {"api_key": "<Admin API key>"}             -> admin
#   UPTEST_ENTERPRISE_ADMIN_CREDENTIALS   {"api_key": "<Enterprise Admin API key>"}  -> enterprise-admin
#   UPTEST_FEDERATION_CREDENTIALS         {"organization_id": "<organization UUID>",
#                                          "federation_rule_id": "<fdrl_... rule granting org:admin>",
#                                          "service_account_id": "<optional svac_... the rule targets>",
#                                          "audience": "<optional projected-token audience,
#                                                       default https://api.anthropic.com>"}  -> admin-federation

NAMESPACE="${CROSSPLANE_NAMESPACE:-upbound-system}"
ORGANIZATION_ID="${UPTEST_ORGANIZATION_ID:-unchecked}"
PROVIDER_NAME="provider-anthropic"

echo "Running setup.sh"

echo "Waiting until provider is healthy..."
${KUBECTL} wait provider.pkg --all --for condition=Healthy --timeout 5m

echo "Waiting for all pods to come online..."
${KUBECTL} -n "${NAMESPACE}" wait --for=condition=Available deployment --all --timeout=5m

# apply_provider_configs NAME CREDENTIALS_SPEC [ORGANIZATION_ID] applies the
# ProviderConfig and the ClusterProviderConfig called NAME with the given
# spec.credentials block and any further spec fields.
apply_provider_configs() {
  local name="$1" spec="$2" organization="${3:-${ORGANIZATION_ID}}"
  cat <<YAML | ${KUBECTL} apply -f -
apiVersion: anthropic.upbound.io/v1beta1
kind: ProviderConfig
metadata:
  name: ${name}
spec:
  organizationID: ${organization}
${spec}
---
apiVersion: anthropic.m.upbound.io/v1beta1
kind: ClusterProviderConfig
metadata:
  name: ${name}
spec:
  organizationID: ${organization}
${spec}
YAML
}

# apply_key_configs NAME SECRET CREDENTIALS stores the credentials JSON in a
# Secret and creates the provider configurations that read it.
apply_key_configs() {
  local name="$1" secret="$2" credentials="$3"
  echo "Creating the ${name} provider configs..."
  ${KUBECTL} -n "${NAMESPACE}" create secret generic "${secret}" --from-literal=credentials="${credentials}" --dry-run=client -o yaml | ${KUBECTL} apply -f -
  apply_provider_configs "${name}" "  credentials:
    source: Secret
    secretRef:
      name: ${secret}
      namespace: ${NAMESPACE}
      key: credentials"
}

if [[ -n "${UPTEST_CLOUD_CREDENTIALS:-}" ]]; then
  apply_key_configs default provider-secret "${UPTEST_CLOUD_CREDENTIALS}"
fi
if [[ -n "${UPTEST_ADMIN_CREDENTIALS:-}" ]]; then
  apply_key_configs admin provider-admin-secret "${UPTEST_ADMIN_CREDENTIALS}"
fi
if [[ -n "${UPTEST_ENTERPRISE_ADMIN_CREDENTIALS:-}" ]]; then
  apply_key_configs enterprise-admin provider-enterprise-admin-secret "${UPTEST_ENTERPRISE_ADMIN_CREDENTIALS}"
fi

# Workload identity federation for the service account, federation and tunnel
# examples, whose endpoints accept only OAuth tokens. The organization must
# already trust the cluster's OIDC issuer through an org:admin federation rule
# (see "Workload identity federation" in the README).
#
# The provider reads a federation profile from its Anthropic config directory.
# The profile names a projected ServiceAccount token, which the Anthropic SDK
# exchanges for an access token and caches in the credentials directory.
if [[ -n "${UPTEST_FEDERATION_CREDENTIALS:-}" ]]; then
  federation_field() {
    jq -r --arg field "$1" '.[$field] // ""' <<<"${UPTEST_FEDERATION_CREDENTIALS}"
  }
  FEDERATION_ORGANIZATION_ID="$(federation_field organization_id)"
  FEDERATION_RULE_ID="$(federation_field federation_rule_id)"
  FEDERATION_SERVICE_ACCOUNT_ID="$(federation_field service_account_id)"
  AUDIENCE="$(federation_field audience)"
  AUDIENCE="${AUDIENCE:-https://api.anthropic.com}"
  if [[ -z "${FEDERATION_ORGANIZATION_ID}" || -z "${FEDERATION_RULE_ID}" ]]; then
    echo "UPTEST_FEDERATION_CREDENTIALS must contain organization_id and federation_rule_id" >&2
    exit 1
  fi
  CONFIG_DIR=/etc/anthropic
  CREDENTIALS_DIR=/var/run/anthropic/credentials
  TOKEN_DIR=/var/run/secrets/anthropic

  echo "Creating the federation profile..."
  # A rule enabled for all workspaces needs a workspace on the exchange or it
  # answers 401; the org:admin endpoints ignore the binding.
  jq -n \
    --arg org "${FEDERATION_ORGANIZATION_ID}" \
    --arg rule "${FEDERATION_RULE_ID}" \
    --arg sa "${FEDERATION_SERVICE_ACCOUNT_ID}" \
    --arg token "${TOKEN_DIR}/token" \
    --arg cache "${CREDENTIALS_DIR}/federation.json" '
      {
        version: "1.0",
        organization_id: $org,
        workspace_id: "default",
        authentication: ({
          type: "oidc_federation",
          federation_rule_id: $rule,
          identity_token: {source: "file", path: $token},
          credentials_path: $cache
        } + (if $sa != "" then {service_account_id: $sa} else {} end))
      }' \
    | ${KUBECTL} -n "${NAMESPACE}" create configmap anthropic-profiles --from-file=federation.json=/dev/stdin --dry-run=client -o yaml \
    | ${KUBECTL} apply -f -

  # Projected tokens carry a jti claim and Anthropic accepts each one once, so
  # the file must rotate faster than the provider exchanges it again. 600 s is
  # the shortest lifetime Kubernetes allows; the kubelet rotates at 80 % of
  # it, well inside the lifetime of the access token.
  echo "Mounting the profile and a projected ServiceAccount token (audience ${AUDIENCE}) into the provider..."
  ${KUBECTL} get deploymentruntimeconfig "runtimeconfig-${PROVIDER_NAME}" -o json \
    | jq --arg aud "${AUDIENCE}" --arg config "${CONFIG_DIR}" --arg cache "${CREDENTIALS_DIR}" --arg token "${TOKEN_DIR}" '
        ["anthropic-identity", "anthropic-profiles", "anthropic-credentials"] as $names
        | .spec.deploymentTemplate.spec.template.spec.volumes =
          ((.spec.deploymentTemplate.spec.template.spec.volumes // []) | map(select(.name as $n | $names | index($n) | not))
            + [
              {name: "anthropic-identity", projected: {sources: [{serviceAccountToken: {audience: $aud, expirationSeconds: 600, path: "token"}}]}},
              {name: "anthropic-profiles", configMap: {name: "anthropic-profiles"}},
              {name: "anthropic-credentials", emptyDir: {}}
            ])
        | .spec.deploymentTemplate.spec.template.spec.containers |= map(
            if .name == "package-runtime" then
              .volumeMounts = ((.volumeMounts // []) | map(select(.name as $n | $names | index($n) | not))
                + [
                  {name: "anthropic-identity", mountPath: $token, readOnly: true},
                  {name: "anthropic-profiles", mountPath: ($config + "/configs"), readOnly: true},
                  {name: "anthropic-credentials", mountPath: $cache}
                ])
              | .env = ((.env // []) | map(select(.name != "ANTHROPIC_CONFIG_DIR")) + [{name: "ANTHROPIC_CONFIG_DIR", value: $config}])
            else . end)
        | del(.metadata.resourceVersion, .metadata.uid, .metadata.creationTimestamp, .metadata.generation, .metadata.managedFields, .status)' \
    | ${KUBECTL} apply -f -

  echo "Waiting for the provider to roll out with the profile..."
  DEPLOY=""
  for _ in $(seq 1 60); do
    DEPLOY=$(${KUBECTL} -n "${NAMESPACE}" get deployment -o name | grep "^deployment.apps/${PROVIDER_NAME}-" | head -1 || true)
    if [[ -n "${DEPLOY}" ]] && ${KUBECTL} -n "${NAMESPACE}" get "${DEPLOY}" -o json | jq -e '.spec.template.spec.volumes[]? | select(.name == "anthropic-profiles")' >/dev/null; then
      break
    fi
    sleep 5
  done
  [[ -n "${DEPLOY}" ]] || { echo "provider deployment not found" >&2; exit 1; }
  ${KUBECTL} -n "${NAMESPACE}" rollout status "${DEPLOY}" --timeout=300s

  echo "Creating the admin-federation provider configs..."
  apply_provider_configs admin-federation "  credentials:
    source: None
  profile: federation" "${FEDERATION_ORGANIZATION_ID}"
fi

${KUBECTL} wait provider.pkg --all --for condition=Healthy --timeout 5m
${KUBECTL} -n "${NAMESPACE}" wait --for=condition=Available deployment --all --timeout=5m
