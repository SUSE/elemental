# Changelog

## v3.1.1

Changes since `v3.1.0`, released from the `release-3.1` branch.

### Fixes

- Fixed OS upgrades failing immediately with `snapshot "extraction-view-..." already exists` after an earlier upgrade was interrupted, e.g. by a power loss. Each OCI unpack from containerd now uses its own snapshot view, and errors creating its lease are reported instead of ignored ([#678](https://github.com/SUSE/elemental/pull/678)).
- Fixed `elemental3ctl upgrade` aborting with `invalid number of fields for fstab line` when `/etc/fstab` contains comment or blank lines. Such lines are now preserved ([#680](https://github.com/SUSE/elemental/pull/680)).
- Fixed pulling Helm charts from repositories whose index references OCI artifacts, such as `https://charts.rancher.io`. Chart versions with build metadata, e.g. `110.0.4+up2.11.4`, failed with a version mismatch, and pulled archives named after a digest were not found ([#694](https://github.com/SUSE/elemental/pull/694)).
- Fixed extracting files, such as the release manifest, from OCI images as an unprivileged user failing with `lchown: operation not permitted` ([#684](https://github.com/SUSE/elemental/pull/684)).
- Corrected the spelling of SELinux in log and error messages ([#686](https://github.com/SUSE/elemental/pull/686)).

### Security

- `elemental3 customize` no longer prints the generated cluster token to the build log. The token is still written to the server configuration in the image ([#679](https://github.com/SUSE/elemental/pull/679)).
- Helm chart names are now escaped when joined onto OCI repository URLs ([#692](https://github.com/SUSE/elemental/pull/692)).
- Updated Go to 1.27.5, including for building the container image, to address CVE-2026-94448, CVE-2026-97030, CVE-2026-78659, CVE-2026-56857, CVE-2026-56866, CVE-2026-97031, CVE-2026-94440, CVE-2026-78667, CVE-2026-78660, CVE-2026-78669, CVE-2026-78663, CVE-2026-94439, CVE-2026-97032, CVE-2026-111943, CVE-2026-97054, CVE-2026-97048, CVE-2026-97049, CVE-2026-97053, CVE-2026-97044, and CVE-2026-97047 ([#697](https://github.com/SUSE/elemental/pull/697)).
- Updated `golang.org/x/net` to v0.64.0 to address CVE-2026-97044 and CVE-2026-97047 ([#697](https://github.com/SUSE/elemental/pull/697)).

### Dependencies

- Updated `github.com/containerd/containerd/v2` to v2.4.3, `github.com/urfave/cli/v3` to v3.15.0, `golang.org/x/crypto` to v0.61.0, and `k8s.io/mount-utils` to v0.37.4, along with indirect dependencies including `google.golang.org/grpc` v1.85.0 ([#689](https://github.com/SUSE/elemental/pull/689), [#699](https://github.com/SUSE/elemental/pull/699), [#690](https://github.com/SUSE/elemental/pull/690), [#701](https://github.com/SUSE/elemental/pull/701), [#681](https://github.com/SUSE/elemental/pull/681), [#702](https://github.com/SUSE/elemental/pull/702)).

### Testing And CI

- Addressed gosec findings reported by golangci-lint 2.16.0 ([#692](https://github.com/SUSE/elemental/pull/692)).
- Updated `actions/setup-go` to v7.1.0 ([#674](https://github.com/SUSE/elemental/pull/674)).
- Updated `github.com/onsi/ginkgo/v2` to v2.36.0 ([#688](https://github.com/SUSE/elemental/pull/688), [#700](https://github.com/SUSE/elemental/pull/700)).

## v3.1.0

Changes since `v3.0.0`. This includes the changes from the `v3.1.0-alpha.20260901` and `v3.1.0-alpha.20261117` pre-releases. Fixes that were also backported to the `release-3.0` branch are marked with the 3.0.x release that first shipped them.

### Highlights

- `elemental3 customize --airgap` builds images that bootstrap Kubernetes and deploy their workloads without network access. Helm charts, RKE2 images, and workload container images are embedded at customization time, and an embedded Hauler registry serves them on the node ([#593](https://github.com/SUSE/elemental/pull/593), [#637](https://github.com/SUSE/elemental/pull/637), [#647](https://github.com/SUSE/elemental/pull/647)).
- `elemental3 customize` caches downloaded artifacts and can run fully offline from a prepared cache with `--cache offline` ([#593](https://github.com/SUSE/elemental/pull/593)).
- Generated Ignition configuration is now shipped as Ignition base config inside an initrd extension, so platform-provided configuration such as cloud user-data can be merged on top of it ([#522](https://github.com/SUSE/elemental/pull/522), [#523](https://github.com/SUSE/elemental/pull/523), [#528](https://github.com/SUSE/elemental/pull/528), [#611](https://github.com/SUSE/elemental/pull/611), [#646](https://github.com/SUSE/elemental/pull/646)).
- Release manifests gained schema `v1`, with Elemental version metadata for Core Platforms and per-chart `priorityUpgrade`. `elemental3 customize` now checks that it is compatible with the selected Core Platform, and still supports Elemental 3.0 Core Platforms ([#534](https://github.com/SUSE/elemental/pull/534), [#635](https://github.com/SUSE/elemental/pull/635), [#631](https://github.com/SUSE/elemental/pull/631), [#646](https://github.com/SUSE/elemental/pull/646), [#644](https://github.com/SUSE/elemental/pull/644)).
- Elemental Lifecycle Manager is now required for Kubernetes deployments and is added by `elemental3 init` ([#639](https://github.com/SUSE/elemental/pull/639), [#559](https://github.com/SUSE/elemental/pull/559)).
- Cloud deployment support (Tech Preview), starting with AWS: external API load balancers, runtime node roles supplied through Ignition, and a Terraform demo deployment ([#578](https://github.com/SUSE/elemental/pull/578), [#579](https://github.com/SUSE/elemental/pull/579), [#601](https://github.com/SUSE/elemental/pull/601), [#602](https://github.com/SUSE/elemental/pull/602)).
- New output formats: a sparse `qcow2` image type with thin per-node overlays, and netboot artifacts for customized ISOs ([#653](https://github.com/SUSE/elemental/pull/653), [#590](https://github.com/SUSE/elemental/pull/590)).
- SLES 16.1 support: SELinux policy refresh during upgrades, no manual RKE2 SELinux module installation, and SELinux-compatible Hauler placement ([#618](https://github.com/SUSE/elemental/pull/618), [#626](https://github.com/SUSE/elemental/pull/626), [#647](https://github.com/SUSE/elemental/pull/647), [#651](https://github.com/SUSE/elemental/pull/651), [#660](https://github.com/SUSE/elemental/pull/660)).

### Breaking Changes

- When Kubernetes is enabled, `release.yaml` must list `elemental-lifecycle-manager` under `components.helm`; otherwise configuration validation fails ([#639](https://github.com/SUSE/elemental/pull/639)).
- `elemental3 customize` rejects Core Platforms whose Elemental version is incompatible or undefined. Supported are the same minor version as `elemental3` and the previous one, e.g. `elemental3` 3.1 accepts 3.0 and 3.1 Core Platforms. v0 manifests with a `metadata` block are treated as Elemental 3.0 ([#631](https://github.com/SUSE/elemental/pull/631), [#646](https://github.com/SUSE/elemental/pull/646)).
- `elemental3 customize --local` is now an alias for `--cache offline` and cannot be combined with another `--cache` mode. `customize` no longer reads images from local container storage or containerd. Seed the cache instead (see [Schema And Definition Changes](#schema-and-definition-changes)). `--local` keeps its previous meaning for the other commands ([#593](https://github.com/SUSE/elemental/pull/593)).
- For Elemental 3.1 Core Platforms, the Ignition configuration generated by `customize` is no longer written to `ignition/config.ign` on the config partition. It is embedded as Ignition base config in an initrd extension instead. As a result, the config partition is labelled `COMBUSTION` instead of `ignition`, unless the first-boot configuration provides `ignition/config.ign`. Tooling that looks up `LABEL=ignition` must handle the new label. Elemental 3.0 Core Platforms keep the previous behavior ([#528](https://github.com/SUSE/elemental/pull/528), [#611](https://github.com/SUSE/elemental/pull/611), [#646](https://github.com/SUSE/elemental/pull/646)).
- The deprecated `elemental3 build` command was removed. Use `elemental3 customize` ([#620](https://github.com/SUSE/elemental/pull/620)).
- When a Helm chart is defined in both the Core Platform and the Solution release manifest, the Core Platform definition now takes precedence ([#559](https://github.com/SUSE/elemental/pull/559)).
- `deployment.yaml` is now parsed strictly, and unknown fields cause an error. Files written by Elemental 3.0 remain valid ([#632](https://github.com/SUSE/elemental/pull/632)).
- When nodes are declared in `kubernetes/cluster.yaml`, Kubernetes configuration now fails on hosts whose hostname matches no declared node instead of silently falling back to the `server` role ([#564](https://github.com/SUSE/elemental/pull/564)).
- Helm charts in `kubernetes/cluster.yaml` can no longer use the name of a Helm chart defined in the release manifests as release name, even when that chart is not enabled, as the Elemental Lifecycle Manager would upgrade them to the release manifest chart. Set a different `releaseName` for such charts ([#474](https://github.com/SUSE/elemental/issues/474)).
- Release manifests using `schema: v1` must not set `metadata.version`. Existing `v0` manifests, including manifests without a `schema` field, are still accepted and migrated automatically ([#534](https://github.com/SUSE/elemental/pull/534)).

### Schema And Definition Changes

Release manifests can use schema `v1`. It drops `metadata.version` and adds optional Elemental version metadata to Core Platform manifests ([#534](https://github.com/SUSE/elemental/pull/534), [#635](https://github.com/SUSE/elemental/pull/635)):

```yaml
# Before (v0, still accepted)
schema: v0
metadata:
  name: suse-core
  version: "1.0"
  creationDate: "2026-11-10"

# After (v1 Core Platform manifest)
schema: v1
metadata:
  name: suse-core
  creationDate: "2026-11-10"
  elemental:
    version: "3.1"                                      # required when elemental is set
    image: registry.example.com/elemental/elemental:3.1 # optional
```

Helm charts in `v1` release manifests can request a priority upgrade by Elemental Lifecycle Manager. Priority charts are upgraded, together with their dependencies, before the OS, RKE2, and remaining Helm upgrades ([#644](https://github.com/SUSE/elemental/pull/644)):

```yaml
schema: v1
components:
  helm:
    charts:
      - chart: system-upgrade-controller
        version: 109.0.2
        namespace: cattle-system
        repository: rancher-charts
        priorityUpgrade: true
```

Kubernetes-enabled configurations must select Elemental Lifecycle Manager ([#639](https://github.com/SUSE/elemental/pull/639)):

```yaml
# release.yaml
components:
  kubernetes: {}
  helm:
    - chart: metallb
    - chart: elemental-lifecycle-manager
```

Air-gapped builds can embed additional images, authenticate to private registries, and provide API versions for Helm chart image discovery ([#593](https://github.com/SUSE/elemental/pull/593), [#664](https://github.com/SUSE/elemental/pull/664)):

```yaml
# kubernetes/cluster.yaml
helm:
  charts:
    - name: cert-manager-fips
      version: "1.19.3"
      targetNamespace: cmf-system
      repositoryName: application-collection
      apiVersions:
        - batch/v1
        - apps/v1/Deployment
embeddedRegistry:
  containerImages:
    - name: registry.rancher.com/rancher/shell:v0.5.0
  registries:
    - uri: registry.example.com
      credentials:
        username: user
        password: pass
```

Locally built images previously consumed through `customize --local` can be seeded into the cache ([#593](https://github.com/SUSE/elemental/pull/593)):

```shell
podman push localhost/release-manifest:dev oci:<PATH_TO_CACHE_DIR>/oci:localhost/release-manifest:dev
podman run -it -v <PATH_TO_CONFIG_DIR>:/config -v <PATH_TO_CACHE_DIR>:/cache $ELEMENTAL_IMAGE customize --type raw --cache offline
```

The Kubernetes API VIP can be served by an external load balancer. When no `nodes` are declared, node roles are read at boot from `/var/lib/elemental/runtime.env`, which can be supplied through runtime Ignition, e.g. cloud user-data ([#578](https://github.com/SUSE/elemental/pull/578)):

```yaml
# kubernetes/cluster.yaml
network:
  apiVIP: 10.0.1.50
  apiHost: api.cluster01.example.com
  apiVIPMode: external   # default: managed
```

```shell
# /var/lib/elemental/runtime.env
NODETYPE=server        # server | agent
IS_INIT_NODE=true      # only on the initializing server; defaults to false
```

ISO images can produce netboot artifacts ([#590](https://github.com/SUSE/elemental/pull/590)):

```yaml
# install.yaml
iso:
  device: /dev/sda
  netbootURL: http://localhost:8080/elemental.iso   # http://, https:// or nfs://
```

Deployment descriptions can define initrd extensions ([#522](https://github.com/SUSE/elemental/pull/522)):

```yaml
bootloader:
  name: grub
  initrdExtensions:
    - /path/to/initrd/extension.cpio
```

### Features

- Added `elemental3 customize --airgap`. It embeds the configured Helm charts as `chartContent` in their HelmChart resources. It also collects container images from templated Helm charts, Kubernetes manifests, release manifest chart image lists, and `embeddedRegistry.containerImages`, and stores them in an embedded registry ([#593](https://github.com/SUSE/elemental/pull/593)).
- Added RKE2 image embedding for air-gapped builds. Image lists are read from the `rke2-images-<set>.linux-<arch>.txt` files in the Core Platform Kubernetes image. The `core` set is always included, plus the configured CNI plugins and any non-default ingress controller ([#637](https://github.com/SUSE/elemental/pull/637)).
- Added `elemental-registry.service`, which serves air-gapped images with Hauler on port 6545 before RKE2 starts. The service is configured as the first mirror endpoint in `registries.yaml` for every registry the images come from. Image data lives in `/var/lib/elemental/registry`, and the Hauler binary is shipped by the OS image, so air-gapped images can also be customized for another architecture ([#593](https://github.com/SUSE/elemental/pull/593), [#647](https://github.com/SUSE/elemental/pull/647), [#663](https://github.com/SUSE/elemental/pull/663)).
- Added an artifact cache to `elemental3 customize` with the `--cache` (`auto`, `offline`, `refresh`, `off`) and `--cache-dir` options. OCI images are kept in an OCI layout under `<cache>/oci`, and downloaded files under `<cache>/files` ([#593](https://github.com/SUSE/elemental/pull/593)).
- Added the `qcow2` image type to `elemental3 customize` and `elemental3ctl build-installer`. Added `customize --overlay <name>` to create thin per-node `<name>.qcow2` overlays on top of the customized image ([#653](https://github.com/SUSE/elemental/pull/653)).
- Added netboot support. When `iso.netbootURL` is set, `customize --type iso` also produces a `<image>-netboot/` directory with the kernel, initrd, and GRUB EFI artifacts that boot the customized ISO from that URL ([#590](https://github.com/SUSE/elemental/pull/590)).
- Added initrd extensions to deployment descriptions and installer media. CPIO archives are loaded ahead of the OS image's stock initrd ([#522](https://github.com/SUSE/elemental/pull/522), [#523](https://github.com/SUSE/elemental/pull/523)).
- Added release manifest schema `v1`, with automatic in-memory migration of `v0` manifests ([#534](https://github.com/SUSE/elemental/pull/534), [#635](https://github.com/SUSE/elemental/pull/635)).
- Added `priorityUpgrade` for Helm charts in `v1` release manifests ([#644](https://github.com/SUSE/elemental/pull/644)).
- Added a compatibility check between `elemental3` and the Core Platform's Elemental version. It warns when `elemental3` is older than the Core Platform within the same minor version ([#631](https://github.com/SUSE/elemental/pull/631), [#646](https://github.com/SUSE/elemental/pull/646)).
- Added `releaseName` to the Helm charts of `kubernetes/cluster.yaml` to set their Helm release name, e.g. to deploy the same chart more than once ([#474](https://github.com/SUSE/elemental/issues/474)).
- Added `network.apiVIPMode: external` for API VIPs served by third-party load balancers. MetalLB and Endpoint Copier Operator are then not deployed ([#578](https://github.com/SUSE/elemental/pull/578)).
- Added runtime node role configuration through `/var/lib/elemental/runtime.env`, so a single customized image can boot as an initializing server, joining server, or agent ([#578](https://github.com/SUSE/elemental/pull/578)).
- Added Terraform automation under `terraform/` to deploy demo single-node and multi-node clusters on AWS with `make -C terraform up` ([#601](https://github.com/SUSE/elemental/pull/601)).
- Added AWS configuration directory and runtime Ignition examples under `examples/elemental/customize/aws` and `examples/elemental/runtime-configs` ([#579](https://github.com/SUSE/elemental/pull/579)).
- Added merge conflict reporting during upgrades. Files changed by both the user and the new OS image are listed in a warning, and the user version is kept ([#508](https://github.com/SUSE/elemental/pull/508)).
- Added `elemental-lifecycle-manager` to the `release.yaml` generated by `elemental3 init` ([#639](https://github.com/SUSE/elemental/pull/639)).
- Added an "Installer" row with the installer ISO image to `elemental3 release-info` ([#553](https://github.com/SUSE/elemental/pull/553)).
- Added `--platform` to `elemental3 release-info`, to inspect release manifest images published only for another architecture than the host one, e.g. `rke2-nvidia64kb-manifest`.

### Changes

- Changed `elemental3 customize` to create a cache under `<config-dir>/cache` by default when no directory is mounted at `/cache`. In the default `auto` mode, images are cached by reference, so mutable tags such as `latest` are served from the cache until `--cache refresh` is used ([#593](https://github.com/SUSE/elemental/pull/593)).
- Changed Ignition handling for Elemental 3.1 Core Platforms. The generated configuration and the translated `butane.yaml` are installed as `/usr/lib/ignition/base.d/10-elemental.ign` and `/usr/lib/ignition/base.d/90-butane.ign` in an initrd extension ([#528](https://github.com/SUSE/elemental/pull/528), [#646](https://github.com/SUSE/elemental/pull/646)).
- Changed Kubernetes provisioning to deliver all generated Kubernetes files under `/var/lib/elemental/kubernetes` through Ignition instead of the overlay tree ([#548](https://github.com/SUSE/elemental/pull/548)).
- Changed `k8s-resource-installer.service` to keep `/var/lib/elemental/kubernetes` after deploying resources instead of deleting it ([#552](https://github.com/SUSE/elemental/pull/552)).
- Changed `k8s-resource-installer.service` to give up after five failed starts within an hour instead of retrying forever ([#655](https://github.com/SUSE/elemental/pull/655)).
- Changed Elemental's base RKE2 configuration to the drop-in `/etc/rancher/rke2/config.yaml.d/00-elemental-base-rke2-config.yaml` instead of appending it to `/etc/rancher/rke2/config.yaml`. Per-node overrides belong in later drop-ins, e.g. `99-*.yaml` ([#578](https://github.com/SUSE/elemental/pull/578)).
- Changed customized images to always contain the init, joining server, and agent RKE2 configurations. Single-node clusters now use the init configuration and get a generated cluster token ([#578](https://github.com/SUSE/elemental/pull/578)).
- Changed `k8s-config-installer.service` to read the optional `/var/lib/elemental/runtime.env`. Without declared nodes, `k8s-resource-installer.service` runs only where `IS_INIT_NODE=true` ([#578](https://github.com/SUSE/elemental/pull/578)).
- Changed `k8s-config-installer.service` to stop installing the RKE2 SELinux module manually for Elemental 3.1 Core Platforms, where it ships preinstalled ([#626](https://github.com/SUSE/elemental/pull/626), [#646](https://github.com/SUSE/elemental/pull/646)).
- Changed Elemental Lifecycle Manager dependency handling: `system-upgrade-controller` is skipped when `rancher` is enabled, and `cert-manager` is skipped when the LCM values set `webhook.cert.createDefault: false` ([#559](https://github.com/SUSE/elemental/pull/559)).
- Changed default and generated system partitions to mount all read-write subvolumes (`/opt`, `/srv`, `/home`, `/usr/local`, in addition to `/etc`, `/var` and `/root`) in the initrd, so Ignition can write to them without redeclaring the `SYSTEM` filesystem ([#654](https://github.com/SUSE/elemental/pull/654)).
- Changed `elemental3 customize --output` to write `image-<timestamp>.<type>` inside the given path when it points to an existing directory ([#311](https://github.com/SUSE/elemental/pull/311)).
- Changed `elemental3 customize` to fail early when the output image already exists ([#532](https://github.com/SUSE/elemental/pull/532)).
- Changed the installer media of `elemental3 customize` to show the system journal on the first virtual terminal instead of a root shell, which moved to the second virtual terminal ([#339](https://github.com/SUSE/elemental/issues/339)).
- Changed the error for Helm charts missing from the release manifests to "helm chart is not defined in the core platform or solution release manifest" ([#654](https://github.com/SUSE/elemental/pull/654)).
- Changed `elemental3 customize` to log every Helm chart it deploys, including the ones from `kubernetes/cluster.yaml` with their version and repository, and to log each release Helm chart only once ([#448](https://github.com/SUSE/elemental/issues/448)).
- Changed the `elemental3` container image to include `helm`, `hauler`, `cpio`, and `qemu-img` ([#593](https://github.com/SUSE/elemental/pull/593), [#647](https://github.com/SUSE/elemental/pull/647), [#528](https://github.com/SUSE/elemental/pull/528), [#653](https://github.com/SUSE/elemental/pull/653)).
- Changed Kubernetes files that hold the cluster token or credentials to be readable by root only (`0600`): the RKE2 `server.yaml`, `init.yaml`, `agent.yaml`, and `registries.yaml`, HelmChart resources, Helm authentication secrets, and user manifests ([#661](https://github.com/SUSE/elemental/pull/661)).
- Changed `elemental3 release-info` to show the Elemental version of a Core Platform instead of an empty "Version" row ([#661](https://github.com/SUSE/elemental/pull/661)).
- Changed the fallback version of untagged builds from `v0.0.1` to `v3.0` and moved version information to the top-level `version` package. Packagers setting ldflags must use `github.com/suse/elemental/v3/version.version` and `github.com/suse/elemental/v3/version.gitCommit` ([#633](https://github.com/SUSE/elemental/pull/633)).

### Fixes

- Fixed "no space left on device" failures with large payloads. Recovery and config partitions are now sized with filesystem headroom that grows with the content ([#654](https://github.com/SUSE/elemental/pull/654)).
- Fixed `HelmChartConfig` resources for core RKE2 charts being applied too late. Manifests that contain only `HelmChartConfig` resources are now written to `/var/lib/rancher/rke2/server/manifests` with an `elemental-` prefix, so RKE2 applies them together with its core charts ([#655](https://github.com/SUSE/elemental/pull/655)).
- Fixed empty or malformed Kubernetes manifests breaking `k8s-resource-installer.service` on the booted node. `customize` now rejects manifests that contain no resource or a resource without `kind` or `apiVersion` ([#655](https://github.com/SUSE/elemental/pull/655)).
- Fixed installs hanging on large disks while systemd-repart discarded the disk. The disk is now discarded once with `blkdiscard` before partitioning (also in v3.0.3) ([#556](https://github.com/SUSE/elemental/pull/556)).
- Fixed `noCopyOnWrite` being ignored for btrfs read-write volumes such as `/var` (also in v3.0.1) ([#509](https://github.com/SUSE/elemental/pull/509)).
- Fixed `kubernetes/config/server.yaml` being ignored on single-node clusters that declare one node (also in v3.0.3) ([#481](https://github.com/SUSE/elemental/pull/481)).
- Fixed OCI Helm chart references when the repository URL ends with a slash. Invalid chart paths are now reported as errors (also in v3.0.3) ([#545](https://github.com/SUSE/elemental/pull/545)).
- Fixed `--verify=false` not disabling TLS certificate verification when pulling remote OCI images ([#583](https://github.com/SUSE/elemental/pull/583)).
- Fixed the installer ISO lookup for OS ISO images with non-default kernel flavors ([#640](https://github.com/SUSE/elemental/pull/640)).
- Fixed `elemental3 customize` panicking when the Core Platform release manifest has no `helm` section. A Core Platform without the `elemental-lifecycle-manager` chart is now reported as such instead of blaming `release.yaml` ([#661](https://github.com/SUSE/elemental/pull/661)).
- Fixed `elemental3 release-info` panicking on release manifests without a `metadata` section ([#661](https://github.com/SUSE/elemental/pull/661)).
- Fixed upgrades on systems with the SELinux policy store under `/etc/selinux` (SLES 16.1) by refreshing the policy before relabeling ([#618](https://github.com/SUSE/elemental/pull/618)).
- Fixed systemd-repart `EBUSY` failures in containers on all architectures by creating loop device nodes whenever running in a container ([#654](https://github.com/SUSE/elemental/pull/654)).
- Fixed images customized for another architecture than the customization host using the host architecture for the root partition type of RAW and qcow2 images and for the EFI boot file of netboot artifacts.
- Fixed the "Release Date" label in `elemental3 release-info` output (also in v3.0.2) ([#527](https://github.com/SUSE/elemental/pull/527)).
- Fixed `make clean` on macOS ([#494](https://github.com/SUSE/elemental/pull/494)).

### Documentation

- Added cloud enablement documentation and cookbook recipes for single-node and multi-node clusters on AWS, replacing the duplicated examples in the image customization guide ([#602](https://github.com/SUSE/elemental/pull/602)).
- Added documentation for air-gapped images, the artifact cache, and `embeddedRegistry` ([#593](https://github.com/SUSE/elemental/pull/593), [#664](https://github.com/SUSE/elemental/pull/664)).
- Documented the three-way merge of snapshotted directories during upgrades and removed custom partitioning guidance ([#471](https://github.com/SUSE/elemental/pull/471)).
- Documented the `priorityUpgrade` release manifest property ([#644](https://github.com/SUSE/elemental/pull/644)).
- Added an air-gapped deployments guide covering requirements, embedded artifacts, building without network access, verification, troubleshooting, and limitations ([#662](https://github.com/SUSE/elemental/pull/662)).
- Documented the platforms images can be customized for, replacing the outdated `x86_64`-only limitation ([#662](https://github.com/SUSE/elemental/pull/662)).
- Fixed the systemd system extensions guide pointing to the removed Linux image guide ([#662](https://github.com/SUSE/elemental/pull/662)).
- Documented release manifest schema `v1` and `metadata.elemental`, and fixed the release manifest guide examples so they pass validation ([#661](https://github.com/SUSE/elemental/pull/661)).
- Documented the `elemental-lifecycle-manager` requirement in the `release.yaml` reference ([#652](https://github.com/SUSE/elemental/pull/652), [#661](https://github.com/SUSE/elemental/pull/661)).
- Rewrote the README and documentation index and dropped the outdated Linux image building guide ([#486](https://github.com/SUSE/elemental/pull/486)).
- Updated the cookbook and examples for SLES 16.1, RKE2 1.37, and aarch64 hosts. The examples now configure Traefik instead of ingress-nginx and select Elemental Lifecycle Manager ([#651](https://github.com/SUSE/elemental/pull/651), [#660](https://github.com/SUSE/elemental/pull/660)).
- Fixed the CAPI template in cookbook Recipe 3 and removed the `/home` filesystem workaround from the docs ([#654](https://github.com/SUSE/elemental/pull/654)).
- Updated `virt-install` examples to use `--boot uefi` instead of hard-coded OVMF firmware paths ([#540](https://github.com/SUSE/elemental/pull/540)).

### Testing And CI

- Split openQA job groups into development and 16.0 groups, switched to `rancher/distros-test-framework`, added Longhorn and LCM tests, and disabled the Rancher deployment test for RKE2 v1.36 ([#491](https://github.com/SUSE/elemental/pull/491), [#507](https://github.com/SUSE/elemental/pull/507), [#515](https://github.com/SUSE/elemental/pull/515), [#541](https://github.com/SUSE/elemental/pull/541)).
- Configured Dependabot to propose daily security updates for the `release-3.0` branch ([#488](https://github.com/SUSE/elemental/pull/488), [#533](https://github.com/SUSE/elemental/pull/533), [#565](https://github.com/SUSE/elemental/pull/565)).
- Added a unit test that validates every example configuration directory and its local release manifest ([#652](https://github.com/SUSE/elemental/pull/652), [#661](https://github.com/SUSE/elemental/pull/661)).
- Stopped monitoring the OBS `sysexts` repository and increased OBS wait timeouts (also in v3.0.4) ([#616](https://github.com/SUSE/elemental/pull/616)).
- Removed leftover `elemental3ctl` system extension references from OBS workflows and test data ([#538](https://github.com/SUSE/elemental/pull/538)).
- Fixed integration test setup by installing `qemu-system-x86` and pinning the runner to `ubuntu-24.04` ([#638](https://github.com/SUSE/elemental/pull/638)).
- Skipped the unit tests, integration tests, and lint for pull requests that only change files they do not use, such as documentation, and deployed the documentation site only when it changes ([#338](https://github.com/SUSE/elemental/issues/338)).
- Updated GitHub Actions `actions/checkout`, `actions/setup-go`, `actions/deploy-pages`, and `golangci/golangci-lint-action` ([#483](https://github.com/SUSE/elemental/pull/483), [#503](https://github.com/SUSE/elemental/pull/503), [#536](https://github.com/SUSE/elemental/pull/536), [#512](https://github.com/SUSE/elemental/pull/512), [#535](https://github.com/SUSE/elemental/pull/535), [#584](https://github.com/SUSE/elemental/pull/584), [#482](https://github.com/SUSE/elemental/pull/482), [#511](https://github.com/SUSE/elemental/pull/511)).

### Dependencies

- Updated Go from 1.26.3 to 1.26.8 ([#603](https://github.com/SUSE/elemental/pull/603)).
- Updated `github.com/containerd/containerd/v2` to v2.4.2 and `github.com/containerd/platforms` to v1.0.0-rc.5 ([#504](https://github.com/SUSE/elemental/pull/504), [#524](https://github.com/SUSE/elemental/pull/524), [#561](https://github.com/SUSE/elemental/pull/561), [#587](https://github.com/SUSE/elemental/pull/587), [#603](https://github.com/SUSE/elemental/pull/603), [#607](https://github.com/SUSE/elemental/pull/607), [#630](https://github.com/SUSE/elemental/pull/630), [#568](https://github.com/SUSE/elemental/pull/568)).
- Updated `github.com/coreos/butane` to v0.29.0; `github.com/coreos/ignition/v2` is now an indirect dependency ([#521](https://github.com/SUSE/elemental/pull/521), [#548](https://github.com/SUSE/elemental/pull/548)).
- Updated `github.com/google/go-containerregistry` to v0.22.1 ([#506](https://github.com/SUSE/elemental/pull/506), [#550](https://github.com/SUSE/elemental/pull/550), [#557](https://github.com/SUSE/elemental/pull/557), [#573](https://github.com/SUSE/elemental/pull/573), [#586](https://github.com/SUSE/elemental/pull/586)).
- Updated `github.com/go-playground/validator/v10` to v10.30.6 ([#484](https://github.com/SUSE/elemental/pull/484), [#585](https://github.com/SUSE/elemental/pull/585), [#608](https://github.com/SUSE/elemental/pull/608), [#641](https://github.com/SUSE/elemental/pull/641)).
- Added `github.com/Masterminds/semver/v3` v3.5.0 as a direct dependency ([#634](https://github.com/SUSE/elemental/pull/634), [#636](https://github.com/SUSE/elemental/pull/636)).
- Updated `github.com/olekukonko/tablewriter` to v1.1.5 ([#598](https://github.com/SUSE/elemental/pull/598)).
- Updated `github.com/onsi/ginkgo/v2` to v2.34.0 and `github.com/onsi/gomega` to v1.44.0 ([#497](https://github.com/SUSE/elemental/pull/497), [#499](https://github.com/SUSE/elemental/pull/499), [#505](https://github.com/SUSE/elemental/pull/505), [#563](https://github.com/SUSE/elemental/pull/563), [#591](https://github.com/SUSE/elemental/pull/591), [#595](https://github.com/SUSE/elemental/pull/595), [#623](https://github.com/SUSE/elemental/pull/623), [#649](https://github.com/SUSE/elemental/pull/649), [#485](https://github.com/SUSE/elemental/pull/485), [#501](https://github.com/SUSE/elemental/pull/501), [#514](https://github.com/SUSE/elemental/pull/514), [#574](https://github.com/SUSE/elemental/pull/574), [#604](https://github.com/SUSE/elemental/pull/604)).
- Updated `github.com/schollz/progressbar/v3` to v3.19.1 ([#520](https://github.com/SUSE/elemental/pull/520)).
- Updated `github.com/sirupsen/logrus` to v1.10.2 ([#562](https://github.com/SUSE/elemental/pull/562), [#569](https://github.com/SUSE/elemental/pull/569), [#575](https://github.com/SUSE/elemental/pull/575)).
- Updated `github.com/urfave/cli/v3` to v3.14.0 ([#496](https://github.com/SUSE/elemental/pull/496), [#498](https://github.com/SUSE/elemental/pull/498), [#513](https://github.com/SUSE/elemental/pull/513), [#567](https://github.com/SUSE/elemental/pull/567), [#599](https://github.com/SUSE/elemental/pull/599), [#606](https://github.com/SUSE/elemental/pull/606), [#609](https://github.com/SUSE/elemental/pull/609)).
- Updated `go.yaml.in/yaml/v3` to v3.0.6 ([#547](https://github.com/SUSE/elemental/pull/547), [#642](https://github.com/SUSE/elemental/pull/642)).
- Updated `golang.org/x/crypto` to v0.59.0 and indirect `golang.org/x/net` to v0.62.0, addressing CVE-2026-56855, CVE-2026-78662, CVE-2026-56864, CVE-2026-56865, and further security advisories ([#495](https://github.com/SUSE/elemental/pull/495), [#524](https://github.com/SUSE/elemental/pull/524), [#560](https://github.com/SUSE/elemental/pull/560), [#581](https://github.com/SUSE/elemental/pull/581), [#592](https://github.com/SUSE/elemental/pull/592), [#624](https://github.com/SUSE/elemental/pull/624), [#656](https://github.com/SUSE/elemental/pull/656)).
- Updated `golang.org/x/sys` to v0.50.0 ([#489](https://github.com/SUSE/elemental/pull/489), [#524](https://github.com/SUSE/elemental/pull/524), [#588](https://github.com/SUSE/elemental/pull/588), [#650](https://github.com/SUSE/elemental/pull/650)).
- Updated `k8s.io/mount-utils` to v0.37.2 ([#500](https://github.com/SUSE/elemental/pull/500), [#546](https://github.com/SUSE/elemental/pull/546), [#566](https://github.com/SUSE/elemental/pull/566), [#572](https://github.com/SUSE/elemental/pull/572), [#605](https://github.com/SUSE/elemental/pull/605), [#643](https://github.com/SUSE/elemental/pull/643)).
- Updated indirect `google.golang.org/grpc` to v1.83.2, addressing GHSA-hrxh-6v49-42gf ([#542](https://github.com/SUSE/elemental/pull/542), [#576](https://github.com/SUSE/elemental/pull/576), [#589](https://github.com/SUSE/elemental/pull/589)).
- Updated indirect `go.opentelemetry.io/otel` modules to v1.47.0 ([#658](https://github.com/SUSE/elemental/pull/658)).
- Updated indirect `github.com/cilium/ebpf` to v0.22.0 ([#558](https://github.com/SUSE/elemental/pull/558)).

### Maintenance

- Added internal CPIO creation and extraction utilities and piped input/output support in the command runner ([#523](https://github.com/SUSE/elemental/pull/523)).
- Refactored the bootloader interface to support initrd extensions ([#522](https://github.com/SUSE/elemental/pull/522)).
- Added the `version` and `pkg/semverutil` packages ([#633](https://github.com/SUSE/elemental/pull/633), [#634](https://github.com/SUSE/elemental/pull/634)).
- Exported Core Platform manifest metadata types ([#543](https://github.com/SUSE/elemental/pull/543)).
- Suppressed a golangci-lint `errcheck` finding in the runner mock ([#629](https://github.com/SUSE/elemental/pull/629)).
- Fixed `AddFileInlineFromReader` silently ignoring read errors ([#661](https://github.com/SUSE/elemental/pull/661)).

## v3.0.4

Changes since `v3.0.3`, released from the `release-3.0` branch.

### Security

- Updated Go to 1.26.8, `github.com/containerd/containerd/v2` to v2.3.6, and `github.com/containerd/platforms` to v1.0.0-rc.5 to address CVE-2026-53493 and related advisories ([#610](https://github.com/SUSE/elemental/pull/610)).
- Updated `golang.org/x/net` to v0.60.0 and `github.com/moby/sys/user` to v0.4.1 to address CVE-2026-78669 and CVE-2026-61801 ([#612](https://github.com/SUSE/elemental/pull/612)).

### Dependencies

- Updated `github.com/go-playground/validator/v10` to v10.30.5, `github.com/schollz/progressbar/v3` to v3.19.1, `go.yaml.in/yaml/v3` to v3.0.5, `golang.org/x/crypto` to v0.57.0, `golang.org/x/sys` to v0.48.0, and `k8s.io/mount-utils` to v0.36.5 ([#612](https://github.com/SUSE/elemental/pull/612)).

### Testing And CI

- Removed `elemental3ctl` system extension packages from OBS PR workflows, stopped monitoring the OBS `sysexts` repository, and increased OBS wait timeouts ([#612](https://github.com/SUSE/elemental/pull/612)).

## v3.0.3

Changes since `v3.0.2`, released from the `release-3.0` branch.

### Fixes

- Fixed installs hanging on large disks while systemd-repart discarded the disk. The disk is now discarded once with `blkdiscard` before partitioning ([#580](https://github.com/SUSE/elemental/pull/580)).
- Fixed `kubernetes/config/server.yaml` being ignored on single-node clusters that declare one node ([#580](https://github.com/SUSE/elemental/pull/580)).
- Fixed OCI Helm chart references when the repository URL ends with a slash. Invalid chart paths are now reported as errors ([#580](https://github.com/SUSE/elemental/pull/580)).

### Security

- Updated `golang.org/x/crypto` to v0.56.0 and indirect dependencies, including `google.golang.org/grpc` v1.83.2, to address CVE-2026-10722, CVE-2026-56854, CVE-2026-56855, CVE-2026-78662, CVE-2026-56864, CVE-2026-56865, and CVE-2026-84304 ([#582](https://github.com/SUSE/elemental/pull/582)).

## v3.0.2

Changes since `v3.0.1`, released from the `release-3.0` branch.

### Fixes

- Fixed the "Release Date" label in `elemental3 release-info` output ([#530](https://github.com/SUSE/elemental/pull/530)).

### Security

- Updated indirect `google.golang.org/grpc` to v1.82.1 to address GHSA-hrxh-6v49-42gf ([#544](https://github.com/SUSE/elemental/pull/544)).

### Dependencies

- Updated `github.com/containerd/containerd/v2` to v2.3.3, `github.com/google/go-containerregistry` to v0.21.7, `github.com/urfave/cli/v3` to v3.10.1, `golang.org/x/crypto` to v0.54.0, `golang.org/x/sys` to v0.47.0, and `k8s.io/mount-utils` to v0.36.2 ([#525](https://github.com/SUSE/elemental/pull/525)).

## v3.0.1

Changes since `v3.0.0`, released from the `release-3.0` branch.

### Fixes

- Fixed `noCopyOnWrite` being ignored for btrfs read-write volumes such as `/var` ([#510](https://github.com/SUSE/elemental/pull/510)).

### Dependencies

- Updated `github.com/containerd/containerd/v2` to v2.3.2 ([#519](https://github.com/SUSE/elemental/pull/519)).

## v3.0.0

Changes since `v3.0.0-alpha.20251212`.

The `v3.1.0-alpha.20260528` pre-release was tagged on `main` at the commit the `release-3.0` branch was created from, and contains the same changes. In addition, `v3.0.0` includes the fix for deleted-file handling in the upgrade three-way merge ([#472](https://github.com/SUSE/elemental/pull/472)), examples switched to the stable `registry.suse.com` release paths ([#476](https://github.com/SUSE/elemental/pull/476)), and support for the renamed `base-os-kernel-default-iso` installer images ([#478](https://github.com/SUSE/elemental/pull/478)).

### Highlights

- RKE2 installation was reworked to use the standard install script and tarball workflow delivered through an OCI image instead of shipping RKE2 as a systemd extension ([#399](https://github.com/SUSE/elemental/pull/399)).
- Release manifests now distinguish Core Platform manifests from Solution manifests, replacing the previous Product terminology across APIs, examples, docs, and resolver code ([#462](https://github.com/SUSE/elemental/pull/462)).
- `elemental3 release-info` was added for inspecting release manifests from local files or OCI images, including readable table and Markdown output ([#392](https://github.com/SUSE/elemental/pull/392), [#407](https://github.com/SUSE/elemental/pull/407)).
- Configuration parsing is now schema-aware and validates image, deployment, Kubernetes, Helm, and release manifest definitions at parse time ([#375](https://github.com/SUSE/elemental/pull/375), [#379](https://github.com/SUSE/elemental/pull/379), [#421](https://github.com/SUSE/elemental/pull/421), [#360](https://github.com/SUSE/elemental/pull/360), [#365](https://github.com/SUSE/elemental/pull/365)).
- Kubernetes customization now supports `registries.yaml`, authenticated Helm repositories, safer config installation, and more robust resource deployment ([#429](https://github.com/SUSE/elemental/pull/429), [#387](https://github.com/SUSE/elemental/pull/387), [#443](https://github.com/SUSE/elemental/pull/443), [#439](https://github.com/SUSE/elemental/pull/439), [#411](https://github.com/SUSE/elemental/pull/411)).
- Local OCI extraction can use a running containerd daemon for already-unpacked images when `--local` and `CONTAINERD_SOCK` are both set ([#422](https://github.com/SUSE/elemental/pull/422)).

### Breaking Changes

- Configuration directories must declare the v0 schema in `install.yaml` ([#375](https://github.com/SUSE/elemental/pull/375)).
- Kubernetes cluster configuration moved from top-level `kubernetes.yaml` to `kubernetes/cluster.yaml` ([#370](https://github.com/SUSE/elemental/pull/370)).
- `release.yaml` no longer accepts the `name` field ([#436](https://github.com/SUSE/elemental/pull/436)).
- Product release manifest terminology was renamed to Solution. Example files and APIs now use names such as `suse-solution-manifest.yaml` and `pkg/manifest/api/solution` ([#462](https://github.com/SUSE/elemental/pull/462)).
- Kubernetes is now a first-class release-manifest component enabled with `components.kubernetes: {}`; RKE2 is no longer selected or represented as a systemd extension ([#399](https://github.com/SUSE/elemental/pull/399)).
- `elemental3 release-info` no longer provides YAML or JSON output modes. Use the source manifest YAML for machine-readable inspection, or table/Markdown output for readable summaries ([#407](https://github.com/SUSE/elemental/pull/407)).

### Schema And Definition Changes

Configuration directories now carry an explicit schema version ([#375](https://github.com/SUSE/elemental/pull/375)):

```yaml
# install.yaml
schema: v0
bootloader: grub
```

Kubernetes cluster configuration moved into the `kubernetes` directory ([#370](https://github.com/SUSE/elemental/pull/370)):

```yaml
# Before
# kubernetes.yaml
nodes:
  - hostname: node1.example
    type: server

# After
# kubernetes/cluster.yaml
nodes:
  - hostname: node1.example
    type: server
```

Release references changed from Product wording and RKE2 systemd extension selection to Solution wording and explicit Kubernetes selection ([#399](https://github.com/SUSE/elemental/pull/399), [#436](https://github.com/SUSE/elemental/pull/436), [#462](https://github.com/SUSE/elemental/pull/462)):

```yaml
# Before
name: suse-product
manifestURI: file://./suse-product-manifest.yaml
components:
  systemd:
    - extension: rke2
  helm:
    - chart: rancher

# After
manifestURI: file://./suse-solution-manifest.yaml
components:
  kubernetes: {}
  helm:
    - chart: rancher
```

Core release manifests now describe the Kubernetes distribution as a first-class component ([#399](https://github.com/SUSE/elemental/pull/399)):

```yaml
# Before
components:
  systemd:
    extensions:
      - name: rke2
        image: registry.example.com/rke2:1.34

# After
components:
  kubernetes:
    version: v1.35.0+rke2r1
    image: registry.example.com/rke2:1.35_1.0
```

Helm credentials can now be provided for release-selected charts and user-defined Kubernetes Helm repositories ([#387](https://github.com/SUSE/elemental/pull/387), [#443](https://github.com/SUSE/elemental/pull/443)):

```yaml
components:
  helm:
    - chart: endpoint-copier-operator
      credentials:
        username: release-user
        password: release-pass

kubernetes:
  helm:
    repositories:
      - name: private-charts
        url: https://charts.example.com
        credentials:
          username: user
          password: pass
        insecureSkipTLSVerify: true
```

Kubernetes configuration can include registry mirror settings ([#429](https://github.com/SUSE/elemental/pull/429)):

```yaml
# kubernetes/config/registries.yaml
mirrors:
  registry.suse.com:
    endpoint:
      - https://registry.suse.com/v2
```

### Features

- Added `elemental3 init` and configuration writing support to scaffold a default configuration directory with `install.yaml`, `release.yaml`, `butane.yaml`, `network/`, and `kubernetes/` ([#384](https://github.com/SUSE/elemental/pull/384)).
- Added `elemental3 release-info` for local file and OCI release manifest inspection, including Markdown output ([#392](https://github.com/SUSE/elemental/pull/392), [#407](https://github.com/SUSE/elemental/pull/407)).
- Added schema-aware parsing and validation for v0 configuration files, release manifests, deployment definitions, Kubernetes, and Helm inputs ([#375](https://github.com/SUSE/elemental/pull/375), [#379](https://github.com/SUSE/elemental/pull/379), [#421](https://github.com/SUSE/elemental/pull/421), [#360](https://github.com/SUSE/elemental/pull/360), [#365](https://github.com/SUSE/elemental/pull/365)).
- Added Kubernetes artifact unpacking from the Core Platform release manifest image ([#399](https://github.com/SUSE/elemental/pull/399)).
- Added `registries.yaml` support under `kubernetes/config` ([#429](https://github.com/SUSE/elemental/pull/429)).
- Added Helm authentication credentials for release-selected charts and user-defined Kubernetes Helm charts, with generated auth secrets for HTTP and OCI chart sources ([#387](https://github.com/SUSE/elemental/pull/387), [#443](https://github.com/SUSE/elemental/pull/443)).
- Added priority manifest deployment so generated auth secrets and other priority resources are applied before HelmChart resources ([#387](https://github.com/SUSE/elemental/pull/387)).
- Added containerd-backed local OCI extraction for images already unpacked in a running containerd daemon ([#422](https://github.com/SUSE/elemental/pull/422)).
- Added progress bars for OCI extraction during customization ([#353](https://github.com/SUSE/elemental/pull/353)).
- Added support for reading local OS images in the Makefile integration flow ([#380](https://github.com/SUSE/elemental/pull/380)).
- Added Docker image targets for `elemental3` and `elemental3ctl` runners ([#324](https://github.com/SUSE/elemental/pull/324)).
- Added custom Discoverable Partitions Specification identifiers for recovery and config partitions, plus architecture-specific root partition identifiers for systemd-repart ([#313](https://github.com/SUSE/elemental/pull/313)).
- Added riscv64 EFI boot file handling ([#380](https://github.com/SUSE/elemental/pull/380)).

### Changes

- Switched default image and artifact examples to `registry.suse.com` ([#400](https://github.com/SUSE/elemental/pull/400)).
- Removed `elemental3ctl` system extension image references from release manifests and examples ([#415](https://github.com/SUSE/elemental/pull/415)).
- Changed release manifest resolution and data structures from Product extension to Solution extension ([#462](https://github.com/SUSE/elemental/pull/462)).
- Changed release-info digest reporting to use image config digests instead of image digests ([#410](https://github.com/SUSE/elemental/pull/410)).
- Changed local OCI extraction to stream from local container storage and use containerd-specific extraction only when both `--local` and `CONTAINERD_SOCK` are set ([#402](https://github.com/SUSE/elemental/pull/402), [#422](https://github.com/SUSE/elemental/pull/422)).
- Changed Kubernetes first-boot installation and configuration to unpack release-provided artifacts, preserve existing RKE2 `config.yaml` content, and fail early when Kubernetes is enabled but absent from the Core Platform manifest ([#399](https://github.com/SUSE/elemental/pull/399), [#439](https://github.com/SUSE/elemental/pull/439)).
- Changed Kubernetes resource creation retries to distinguish real failures from `AlreadyExists` responses ([#411](https://github.com/SUSE/elemental/pull/411)).
- Changed reset/install partitioning to stop forcing a sector size for systemd-repart ([#463](https://github.com/SUSE/elemental/pull/463)).
- Changed recovery and config partitions to use ext4 by default and adjusted installer-media recovery partition sizing ([#337](https://github.com/SUSE/elemental/pull/337)).
- Changed deployment partition role naming from `data` to `generic`, added a dedicated `config` role, and set the default crypto policy explicitly ([#313](https://github.com/SUSE/elemental/pull/313), [#365](https://github.com/SUSE/elemental/pull/365)).
- Changed overlay handling so customization only sets an overlay tree when an overlay directory exists ([#442](https://github.com/SUSE/elemental/pull/442)).
- Changed SELinux upgrade relabeling to distinguish immutable, snapshotted, and shared persistent paths; shared persistent paths are excluded from forced relabeling and trigger first-boot autorelabeling when needed ([#450](https://github.com/SUSE/elemental/pull/450), [#453](https://github.com/SUSE/elemental/pull/453), [#455](https://github.com/SUSE/elemental/pull/455)).
- Changed CLI plumbing from `urfave/cli/v2` to `urfave/cli/v3` and consolidated common flag names/descriptions ([#350](https://github.com/SUSE/elemental/pull/350)).
- Changed build and test targets to use explicit runner images and explicit `ROOTLESSKIT=yes` for rootlesskit tests ([#324](https://github.com/SUSE/elemental/pull/324), [#434](https://github.com/SUSE/elemental/pull/434)).
- Removed deprecated `elemental3 build` references from docs and workflows ([#366](https://github.com/SUSE/elemental/pull/366)).

### Fixes

- Fixed Helm authentication for HTTP chart repositories ([#443](https://github.com/SUSE/elemental/pull/443)).
- Fixed split-mode overlay directory handling ([#442](https://github.com/SUSE/elemental/pull/442)).
- Fixed `elemental3 init` so it avoids overwriting existing configuration and accepts the target directory as a positional argument ([#398](https://github.com/SUSE/elemental/pull/398)).
- Fixed RKE2 installation flow to exit early when the install script fails ([#399](https://github.com/SUSE/elemental/pull/399)).
- Fixed kernel command-line handling so the same value is not added more than once ([#361](https://github.com/SUSE/elemental/pull/361)).
- Fixed riscv64 bootloader support where shim is not available ([#380](https://github.com/SUSE/elemental/pull/380)).
- Fixed first-run behavior in arm64 containers by creating loop device nodes when needed ([#406](https://github.com/SUSE/elemental/pull/406)).
- Fixed local OCI unpack tests so they do not depend on static tag digests ([#402](https://github.com/SUSE/elemental/pull/402)).
- Fixed logger calls that attempted unsupported error wrapping ([#425](https://github.com/SUSE/elemental/pull/425)).
- Fixed mocked runner debug messages and formatting support ([#426](https://github.com/SUSE/elemental/pull/426), [#427](https://github.com/SUSE/elemental/pull/427)).
- Fixed integer conversion risks by using `uint64` for disk size conversions and MiB values ([#464](https://github.com/SUSE/elemental/pull/464)).
- Fixed typos and codespell findings across code, docs, examples, and comments, including Podman command syntax in documentation ([#328](https://github.com/SUSE/elemental/pull/328), [#329](https://github.com/SUSE/elemental/pull/329), [#362](https://github.com/SUSE/elemental/pull/362), [#454](https://github.com/SUSE/elemental/pull/454), [#468](https://github.com/SUSE/elemental/pull/468)).

### Documentation

- Added first-time-use cookbook, documentation index, troubleshooting guide, toolbox documentation, and systemd system extension documentation ([#390](https://github.com/SUSE/elemental/pull/390), [#391](https://github.com/SUSE/elemental/pull/391), [#320](https://github.com/SUSE/elemental/pull/320), [#270](https://github.com/SUSE/elemental/pull/270)).
- Expanded filesystem layout documentation and replaced the old filesystem modes page ([#376](https://github.com/SUSE/elemental/pull/376)).
- Updated release manifest, configuration directory, and image customization docs for Solution terminology, `schema: v0`, `kubernetes/cluster.yaml`, Kubernetes release manifest components, Helm credentials, `registries.yaml`, and the revamped RKE2 installation workflow ([#370](https://github.com/SUSE/elemental/pull/370), [#375](https://github.com/SUSE/elemental/pull/375), [#387](https://github.com/SUSE/elemental/pull/387), [#399](https://github.com/SUSE/elemental/pull/399), [#421](https://github.com/SUSE/elemental/pull/421), [#429](https://github.com/SUSE/elemental/pull/429), [#462](https://github.com/SUSE/elemental/pull/462)).
- Updated single-node and multi-node customization examples, network addresses, and registry mirror examples ([#399](https://github.com/SUSE/elemental/pull/399), [#429](https://github.com/SUSE/elemental/pull/429)).
- Clarified the purpose and audience of the Ignition integration documentation ([#435](https://github.com/SUSE/elemental/pull/435)).
- Removed the Integration Tests badge from README/status surfaces ([#420](https://github.com/SUSE/elemental/pull/420)).

### Testing And CI

- Added OBS pull request workflows, local OBS wait actions, and PR-only integration tests that wait for OBS artifacts before running ([#319](https://github.com/SUSE/elemental/pull/319), [#351](https://github.com/SUSE/elemental/pull/351), [#357](https://github.com/SUSE/elemental/pull/357), [#358](https://github.com/SUSE/elemental/pull/358)).
- Added customize ISO/RAW integration tests and configuration-directory test data ([#331](https://github.com/SUSE/elemental/pull/331)).
- Reworked openQA job groups around Elemental container, ISO image, OS image, release manifest, and RKE2 container validation ([#359](https://github.com/SUSE/elemental/pull/359), [#377](https://github.com/SUSE/elemental/pull/377), [#393](https://github.com/SUSE/elemental/pull/393), [#408](https://github.com/SUSE/elemental/pull/408), [#412](https://github.com/SUSE/elemental/pull/412)).
- Added or updated openQA coverage for release manifest validation, customize ISO/RAW generation, recovery testing, FIPS testing, single-node Kubernetes, multi-node Kubernetes, newer Rancher versions, and RKE2 validation; RKE2-oriented tests now use 8 GiB RAM ([#377](https://github.com/SUSE/elemental/pull/377), [#408](https://github.com/SUSE/elemental/pull/408), [#412](https://github.com/SUSE/elemental/pull/412), [#428](https://github.com/SUSE/elemental/pull/428)).
- Added a `lint` Makefile target ([#367](https://github.com/SUSE/elemental/pull/367)).
- Pinned GitHub Actions to commit SHAs, disabled persistent checkout credentials, and disabled Go action caching where credentials could persist unexpectedly ([#467](https://github.com/SUSE/elemental/pull/467)).
- Switched workflow package installation commands from `apt` to `apt-get` ([#348](https://github.com/SUSE/elemental/pull/348)).
- Added rootlesskit-gated unit test execution ([#434](https://github.com/SUSE/elemental/pull/434)).
- Added unit tests for `init`, `release-info`, configuration validation, release manifest validation, `registries.yaml`, containerd extraction, partition handling, SELinux relabeling, and Kubernetes setup ([#384](https://github.com/SUSE/elemental/pull/384), [#392](https://github.com/SUSE/elemental/pull/392), [#360](https://github.com/SUSE/elemental/pull/360), [#379](https://github.com/SUSE/elemental/pull/379), [#429](https://github.com/SUSE/elemental/pull/429), [#434](https://github.com/SUSE/elemental/pull/434), [#313](https://github.com/SUSE/elemental/pull/313), [#455](https://github.com/SUSE/elemental/pull/455), [#399](https://github.com/SUSE/elemental/pull/399)).
- Moved test assets under `tests/testdata` ([#331](https://github.com/SUSE/elemental/pull/331)).

### Dependencies

- Updated Go from 1.25 to 1.26.3 ([#452](https://github.com/SUSE/elemental/pull/452)).
- Updated `github.com/containerd/containerd/v2` to v2.3.1 and added `github.com/containerd/platforms` ([#321](https://github.com/SUSE/elemental/pull/321), [#385](https://github.com/SUSE/elemental/pull/385), [#422](https://github.com/SUSE/elemental/pull/422), [#466](https://github.com/SUSE/elemental/pull/466)).
- Updated `github.com/coreos/butane` to v0.28.0 ([#343](https://github.com/SUSE/elemental/pull/343), [#374](https://github.com/SUSE/elemental/pull/374), [#461](https://github.com/SUSE/elemental/pull/461)).
- Updated `github.com/coreos/ignition/v2` to v2.26.0 ([#317](https://github.com/SUSE/elemental/pull/317), [#323](https://github.com/SUSE/elemental/pull/323), [#461](https://github.com/SUSE/elemental/pull/461)).
- Updated `github.com/google/go-containerregistry` to v0.21.6 ([#369](https://github.com/SUSE/elemental/pull/369), [#373](https://github.com/SUSE/elemental/pull/373), [#381](https://github.com/SUSE/elemental/pull/381), [#413](https://github.com/SUSE/elemental/pull/413), [#444](https://github.com/SUSE/elemental/pull/444)).
- Added `github.com/go-playground/validator/v10` ([#360](https://github.com/SUSE/elemental/pull/360), [#365](https://github.com/SUSE/elemental/pull/365), [#379](https://github.com/SUSE/elemental/pull/379), [#409](https://github.com/SUSE/elemental/pull/409)).
- Added `github.com/olekukonko/tablewriter` for release-info output ([#392](https://github.com/SUSE/elemental/pull/392), [#407](https://github.com/SUSE/elemental/pull/407)).
- Added `github.com/schollz/progressbar/v3` for OCI extraction progress ([#353](https://github.com/SUSE/elemental/pull/353)).
- Updated `github.com/urfave/cli` from v2 to v3.9.0 ([#350](https://github.com/SUSE/elemental/pull/350), [#356](https://github.com/SUSE/elemental/pull/356), [#372](https://github.com/SUSE/elemental/pull/372), [#405](https://github.com/SUSE/elemental/pull/405), [#446](https://github.com/SUSE/elemental/pull/446)).
- Updated `github.com/onsi/ginkgo/v2` to v2.29.0 and `github.com/onsi/gomega` to v1.40.0 ([#314](https://github.com/SUSE/elemental/pull/314), [#316](https://github.com/SUSE/elemental/pull/316), [#334](https://github.com/SUSE/elemental/pull/334), [#336](https://github.com/SUSE/elemental/pull/336), [#345](https://github.com/SUSE/elemental/pull/345), [#354](https://github.com/SUSE/elemental/pull/354), [#355](https://github.com/SUSE/elemental/pull/355), [#423](https://github.com/SUSE/elemental/pull/423), [#432](https://github.com/SUSE/elemental/pull/432), [#445](https://github.com/SUSE/elemental/pull/445)).
- Updated `github.com/sirupsen/logrus` to v1.9.4 ([#344](https://github.com/SUSE/elemental/pull/344)).
- Updated `golang.org/x/crypto` to v0.52.0 ([#318](https://github.com/SUSE/elemental/pull/318), [#335](https://github.com/SUSE/elemental/pull/335), [#364](https://github.com/SUSE/elemental/pull/364), [#386](https://github.com/SUSE/elemental/pull/386), [#414](https://github.com/SUSE/elemental/pull/414), [#441](https://github.com/SUSE/elemental/pull/441), [#459](https://github.com/SUSE/elemental/pull/459)).
- Updated `golang.org/x/sys` to v0.45.0 ([#440](https://github.com/SUSE/elemental/pull/440)).
- Updated `k8s.io/mount-utils` to v0.36.1 ([#315](https://github.com/SUSE/elemental/pull/315), [#322](https://github.com/SUSE/elemental/pull/322), [#363](https://github.com/SUSE/elemental/pull/363), [#371](https://github.com/SUSE/elemental/pull/371), [#397](https://github.com/SUSE/elemental/pull/397), [#447](https://github.com/SUSE/elemental/pull/447)).
- Updated transitive Docker, OpenTelemetry, gRPC, protobuf, Kubernetes, and containerd-related dependencies through the Go module graph ([#452](https://github.com/SUSE/elemental/pull/452), [#465](https://github.com/SUSE/elemental/pull/465), [#466](https://github.com/SUSE/elemental/pull/466)).

### Maintenance

- Bumped license years to 2026 and added a license bump script ([#325](https://github.com/SUSE/elemental/pull/325)).
- Added constants based on goconst linter findings ([#433](https://github.com/SUSE/elemental/pull/433)).
- Reduced noisy sync logging and improved progress reporting for customization ([#353](https://github.com/SUSE/elemental/pull/353)).
- Updated platform library usage and image build logic for the new runner targets ([#422](https://github.com/SUSE/elemental/pull/422), [#324](https://github.com/SUSE/elemental/pull/324)).
- Moved OBS wait logic into local reusable actions and scripts, and removed pull-request-specific shell logic ([#351](https://github.com/SUSE/elemental/pull/351), [#358](https://github.com/SUSE/elemental/pull/358), [#357](https://github.com/SUSE/elemental/pull/357)).
- Improved wording, comments, and error messages across CLI, containerd, bootloader, installer, repartitioning, SELinux, and test code ([#328](https://github.com/SUSE/elemental/pull/328), [#329](https://github.com/SUSE/elemental/pull/329), [#362](https://github.com/SUSE/elemental/pull/362), [#425](https://github.com/SUSE/elemental/pull/425), [#468](https://github.com/SUSE/elemental/pull/468)).
