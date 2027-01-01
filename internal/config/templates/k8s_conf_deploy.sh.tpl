#!/bin/bash

set -uo pipefail

: "${K8S_DIR:={{ .KubernetesDir }}}"
: "${INIT_PATH:=${K8S_DIR}/init.yaml}"
: "${REGFILE:=${K8S_DIR}/registries.yaml}"
: "${BASE_CONF_NAME:=00-elemental-base-rke2-config.yaml}"

declare -A hosts

{{- range .Nodes }}
hosts[{{ .Hostname }}]={{ .Type }}
{{- end }}

# This is to support both static and DHCP configurations
HOSTNAME=$(</etc/hostname)
[[ -z "${HOSTNAME}" ]] \
  && HOSTNAME=$(</proc/sys/kernel/hostname)

: "${NODETYPE:=${hosts[$HOSTNAME]:-}}"
[[ -z "${NODETYPE}" ]] && {
  echo "Error: Undeclared 'NODETYPE' for hostname '${HOSTNAME}'" >&2
  exit 1
}

is_init_node=false
{{- if .InitNode.Hostname }}
[[ "${HOSTNAME}" == "{{ .InitNode.Hostname }}" ]] && is_init_node=true
{{- end }}

: "${IS_INIT_NODE:=${is_init_node}}"
CONFIGFILE="${K8S_DIR}/${NODETYPE}.yaml"
[[ "${IS_INIT_NODE}" == "true" ]] && CONFIGFILE="${INIT_PATH}"

RKE2_CFG_DROP_IN_PATH="/etc/rancher/rke2/config.yaml.d"
mkdir -p "${RKE2_CFG_DROP_IN_PATH}"
cp "${CONFIGFILE}" "${RKE2_CFG_DROP_IN_PATH}/${BASE_CONF_NAME}"

if [[ -e "${REGFILE}" ]]; then
  cp "${REGFILE}" /etc/rancher/rke2/registries.yaml
fi

{{- if and .APIVIP4 .APIHost }}
grep -q "{{ .APIVIP4 }} {{ .APIHost }}" /etc/hosts \
  || echo "{{ .APIVIP4 }} {{ .APIHost }}" >> /etc/hosts
{{- end }}

{{- if and .APIVIP6 .APIHost }}
grep -q "{{ .APIVIP6 }} {{ .APIHost }}" /etc/hosts \
  || echo "{{ .APIVIP6 }} {{ .APIHost }}" >> /etc/hosts
{{- end }}

echo "Installing RKE2 from embedded artifacts..."

export INSTALL_RKE2_ARTIFACT_PATH="{{ .InstallPath }}"
export INSTALL_RKE2_TAR_PREFIX=/opt/rke2

if ! sh "{{ .InstallScript }}"; then
  echo "Error: RKE2 installation failed" >&2
  exit 1
fi

{{- if eq .NodePassword "stable" }}

# Derive a stable RKE2 node password from the cluster token and the machine identity,
# so this node is accepted again when it re-registers after losing its local state
# (e.g. RAM disk based nodes after a reboot). RKE2 only generates a random password
# if /etc/rancher/node/password does not exist.
NODE_PASSWORD_FILE=/etc/rancher/node/password
machine_id=$(tr -d '[:space:]' 2>/dev/null < /sys/class/dmi/id/product_uuid | tr '[:upper:]' '[:lower:]')
case "${machine_id}" in
  ""|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff|03000200-0400-0500-0006-000700080009)
    echo "Warning: no usable SMBIOS UUID, falling back to /etc/machine-id for the node password" >&2
    machine_id=$(tr -d '[:space:]' 2>/dev/null < /etc/machine-id)
    ;;
esac

token=$(sed -nE 's/^token:[[:space:]]*//p' "${CONFIGFILE}" | head -n1 | tr -d "\"'[:space:]")
if [[ -n "${token}" && -n "${machine_id}" ]]; then
  mkdir -p "$(dirname "${NODE_PASSWORD_FILE}")"
  (umask 077 && printf '%s' "${token}:${machine_id}" | sha256sum | cut -c1-32 | tr -d '\n' > "${NODE_PASSWORD_FILE}")
else
  echo "Warning: unable to derive a stable node password, RKE2 will generate a random one" >&2
fi
{{- end }}

systemctl enable --now "rke2-${NODETYPE}.service"
