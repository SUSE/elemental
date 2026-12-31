# Image Customization

This section provides an overview of how the `elemental3` command-line interface enables users to customize and extend an image that is based on a specific set of components defined in a [release manifest](release-manifest.md).

For general information about the customization process, refer to the [Customization Process](#customization-process) section.

For information on building images for air-gapped environments, refer to the [Air-gapped Deployments](airgapped-deployments.md) guide.

For information on how to boot a customized image, refer to the [Booting a customized image](#booting-a-customized-image) section.

For real-life examples, refer to the deployment scenario examples in the [Cookbook](../docs/cookbook-first-time-use.md#scope-and-audience) documentation. 

## Customization Process

The customization process is executed through the `elemental3 customize` command.

As part of the command, users are expected to provide:

1. **Specifications for the image** - these are defined as options to the command itself. Available specification options can be viewed by calling the command's help message: `elemental3 customize -h`.
2. **Information about the desired state of the image** - this is done through the definition of a configuration directory that the user creates beforehand. For more information on the directory itself, refer to the [Configuration Directory Guide](configuration-directory.md).

Please familiarize yourself with both points before attempting to customize your first image.

For further understanding of the customization process, you can also refer to the following sections:

- [Supported platforms](#supported-platforms) - for the platforms that images can be customized for.
- [Overview](#overview) - for a high-level description of the steps that the customization process goes through.
- [Execution](#execution) - for supported methods to trigger the customization process.

### Supported platforms

Images can be customized for `linux/amd64` and `linux/arm64`. The target platform is selected with the `--platform` option, which defaults to the architecture of the customization host, and does not need to match it. For example, `linux/arm64` images can be customized on an `x86_64` host.

The release manifests must provide the operating system and Kubernetes artifacts for the selected platform.

### Overview

> **NOTE**: The user is able to customize Linux-only images by **excluding** Kubernetes resources and deployments from the configuration directory (regardless of whether this is under `kubernetes/manifests`, `kubernetes/cluster.yaml` or `release.yaml`). This is currently an implicit process, but it is possible that an explicit option for it (e.g. a flag) is added at a later stage.

This section provides a high-level overview of the steps that Elemental's tooling goes through in order to produce a customized and extended image.

*Steps:*
1. Parse the user provided image specifications.
1. Parse the configuration directory that the user has defined in the image specification.
1. Parse the [solution release manifest](release-manifest.md#solution-release-manifest) that the user has defined as a [release reference](configuration-directory.md#solution-release-reference) in the `release.yaml` file of the configuration directory.
1. Pull and parse the [core platform release manifest](release-manifest.md#core-platform-release-manifest) that the aforementioned solution manifest extends.
1. Begin the customization process:
   1. Unpack the pre-built installer ISO that is defined in the `core platform` release manifest.
   1. Prepare for Kubernetes cluster creation and resource deployment:
      1. Prepare Helm charts and Kubernetes manifests
      1. Download RKE2 artifacts (tarball, checksums) and install script.
      1. For [air-gapped images](#air-gapped-images), embed the Helm charts, the RKE2 container images, and the container images used by the workloads.
   1. Prepare any other overlays or firstboot configurations based on what was defined in the configuration directory.
   1. Produce a description of the desired installation state and merge it with the installer ISO description.
   1. Produce the final desired image type.
1. Mark customization as completed.

![image](images/customize-process.png)

### Execution

Starting the customization process can be done either by directly working with the `elemental3` binary, or by using the `elemental3` container image. Below you can find the minimum set of options for running both use cases.

#### Binary

```shell
sudo elemental3 customize --type <raw/qcow2/iso/ramdisk-iso> --config-dir <path>
```

> **IMPORTANT:** The above process is long running, as it involves pulling multiple component images over the network.
> Downloaded artifacts are cached under `<config-dir>/cache` and are reused for future runs.

Unless configured otherwise, after execution, the resulting ready-to-boot image will reside in the configuration directory path and use the `image-<timestamp>.<image-type>` naming format.

> **NOTE:** You can specify another path for the output using the `--output (-o)` option, however, be mindful if running Elemental 3 from a container,
> as it would require including the mounted configuration directory as a prefix (e.g. --output /config/<desired-path>).

#### Container image

> **NOTE:** This section assumes you have pulled the `elemental3` container image and referenced it in the `ELEMENTAL_IMAGE` variable.

Run the customization process:

* For a RAW disk image:
   ```shell
   podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE customize --type raw
   ```

* For a sparse qcow2 disk image:
   ```shell
   podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE customize --type qcow2
   ```

* For ISO media:
   ```shell
   podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE customize --type iso
   ```

* For a live ISO running from a RAM disk (diskless nodes, see [RAM disk ISOs](#ram-disk-isos)):
   ```shell
   podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE customize --type ramdisk-iso
   ```

> **IMPORTANT:** The above process is long running, as it involves pulling multiple component images over the network.
> For a quicker execution of subsequent runs, mount a directory from the host at `/cache`:
>
>   ```shell
>   podman run -it -v <PATH_TO_CONFIG_DIR>:/config -v <PATH_TO_CACHE_DIR>:/cache $ELEMENTAL_IMAGE customize --type <raw/iso>
>   ```

Unless configured otherwise, the above process will produce a customized RAW, qcow2 or ISO image under the specified `<PATH_TO_CONFIG_DIR>` directory.

### qcow2 images

The `qcow2` image type produces the same disk layout as the `raw` type, but stored in a sparse qcow2 file. The virtual disk size
is set by `raw.diskSize` in `install.yaml`, while the file only holds the data actually written to the image. The operating system
partitions are created and grown to fill the virtual disk on first boot, so the image file stays at its minimum size.

#### Per-node overlays

Multi-node deployments boot every node from the same image (each node picks its configuration at boot, e.g. network settings
matched by MAC address). Instead of copying the image once per node, use `--overlay <name>` to create a thin qcow2 overlay per
node on top of the customized image:

```shell
podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE customize --type qcow2 \
    --output /config/base.qcow2 --overlay node1,node2,node3
```

This creates `base.qcow2` plus `node1.qcow2`, `node2.qcow2` and `node3.qcow2` next to it. Each overlay starts empty and only stores
the data written by its node, so the nodes diverge over time while sharing the unmodified data of the base image. The flag can be
repeated or given a comma separated list, and `.qcow2` is appended to names that do not already have it.

The base image path is recorded in each overlay relative to the overlay itself, so keep the base image in the same directory when
moving or copying the images. Do not modify or boot the base image directly once overlays depend on it.

### RAM disk ISOs

The `ramdisk-iso` image type produces a live ISO for nodes without local storage, e.g. Kubernetes worker nodes provisioned through
the Metal3 `live-iso` option. The output file uses the `.iso` extension.

Every time the ISO boots, the initrd creates a RAM disk, installs the operating system into it exactly as the `iso` type installs
it into a disk (same partition layout, without the recovery partition) and then boots the installed system from it. The
configuration from the configuration directory (network, Kubernetes, Ignition/Butane, custom scripts, etc.) is applied as on any
other first boot. The ISO is no longer used once the node has booted, and virtual media can be detached at that point.

As a consequence:

* Nodes do not keep any state across reboots: every boot is a fresh installation and first boot. Persistent data must be kept
  outside of the node, e.g. on network storage.
* Nodes are not upgraded in place. To upgrade, customize a new ISO based on the new release and boot the nodes from it.
  Set the cluster `token` in the Kubernetes server configuration (see [Kubernetes Directory](configuration-directory.md#kubernetes-directory)):
  otherwise a new token is generated on every customization, and nodes booted from a new ISO cannot join the existing cluster.
* Kubernetes nodes join the cluster again with the same hostname on every boot. To allow this, the RKE2 node password is derived
  from the cluster token and the machine identity by default, see `nodePassword` in the
  [cluster.yaml](configuration-directory.md#clusteryaml) documentation. The token must be part of the node configuration file.

The RAM disk is a sparse file on a `tmpfs`, so its size, `ramDisk.size` in `install.yaml` (`16G` by default), is a limit rather
than a reservation: memory is only consumed as data is written to it and released again when data is deleted. Plan the node memory
for the operating system plus everything written to the disk at runtime, such as container images, container writable layers,
logs and `emptyDir` volumes. As a reference, a worker node running a handful of workloads uses around 6GiB of RAM disk. When the
RAM disk is full, writes fail as they would on a full disk. Note that the RAM disk pages written on behalf of a workload are
charged to the memory cgroup of the writing process, e.g. container images pulled by RKE2 count against the RKE2 service memory.

`iso.device` from `install.yaml` is ignored for this image type, and `ramDisk.size` is only used by it. The ISO is booted with the
kernel command line of the installed system (`kernelCmdLine` from `install.yaml`).

To boot a node from the ISO with Metal3, reference the image from the `BareMetalHost` with the `live-iso` disk format:

```yaml
apiVersion: metal3.io/v1alpha1
kind: BareMetalHost
metadata:
  name: worker-1
spec:
  online: true
  image:
    url: http://images.example.com/elemental-ramdisk.iso
    format: live-iso
```

The node boots from the ISO through virtual media, and installs into a RAM disk again whenever it is booted from it.

#### Netboot

As for the `iso` type, setting `iso.netbootURL` in `install.yaml` creates a `<image-name>-netboot` directory next to the ISO,
holding the bootloader, kernel and initrd to boot the nodes over the network (PXE or UEFI HTTP boot). The netboot directory has to
be served by the netboot infrastructure (e.g. TFTP or HTTP), and the ISO itself from `iso.netbootURL`.

When netbooted, the initrd brings up a temporary network, fetches the ISO from `iso.netbootURL` and installs from it into the
RAM disk:

* `http://` and `https://` URLs are downloaded into memory for the installation, so the node needs additional memory of the size of
  the ISO while it boots. The memory is released once the installation completed.
* `nfs://<host>/<path>/<file>.iso` URLs are mounted, the directory holding the ISO is mounted read-only from the NFS server.

The temporary network uses DHCP on all interfaces, or the `ip=` parameters of the netboot kernel command line if any. It is
removed once the ISO is no longer needed, and the node then configures its network as when booting the ISO from its own media,
from the configuration directory (e.g. static configurations from the [network](configuration-directory.md#network) directory) or
with DHCP otherwise.

### Cache configurations

During the customization process, artifacts downloaded during customization can be optionally cached to speed up future builds.

The cache is controlled by the following `elemental3 customize` options:

* `--cache` - (Optional) Cache mode, `auto` if unspecified.
  * `auto` - serves cached artifacts and downloads any that are missing.
  * `offline` - serves cached artifacts only, never downloads and fails on the first missing artifact. For customizing images without reaching over the network.
  * `refresh` - discards the previously cached artifacts and downloads everything again.
  * `off` - neither uses nor populates the cache.
* `--local` - (Optional) Alias for `--cache offline`.

Default run, cached artifacts will reside under `<PATH_TO_CONFIG_DIR>/cache` on the host machine:
```shell
podman run -it \
  -v <PATH_TO_CONFIG_DIR>:/config \
  $ELEMENTAL_IMAGE \
  customize --type <raw/iso>
```

Offline run, only previously cached artifacts are used and the process fails if any of them is missing.
Adding `--network none` ensures nothing is downloaded during customization:
```shell
podman run -it --network none \
  -v <PATH_TO_CONFIG_DIR>:/config \
  -v <PATH_TO_CACHE_DIR>:/cache \
  $ELEMENTAL_IMAGE \
  customize --type <raw/iso> \
  --cache offline
```

Refresh run, previously cached artifacts are discarded and downloaded again:
```shell
podman run -it \
  -v <PATH_TO_CONFIG_DIR>:/config \
  -v <PATH_TO_CACHE_DIR>:/cache \
  $ELEMENTAL_IMAGE \
  customize --type <raw/iso> \
  --cache refresh
```

No cache run, artifacts will not be cached and previously cached artifacts will be ignored:
```shell
podman run -it \
  -v <PATH_TO_CONFIG_DIR>:/config \
  $ELEMENTAL_IMAGE \
  customize --type <raw/iso> \
  --cache off
```

> **NOTE:** A container image with the `latest` tag, is served from the cache until the cache is refreshed.

For locally built release manifests not served by a registry, the easiest way to seed them into the cache is:
```shell
podman push \
  localhost/release-manifest:dev \
  oci:<PATH_TO_CACHE_DIR>/oci:localhost/release-manifest:dev
```

## Air-gapped images

Passing the `--airgap` option to `elemental3 customize` produces an image that creates its Kubernetes cluster and 
deploys its workloads without any network access by embedding all of the necessary artifacts into the image at customization time.

This includes: 
* **Kubernetes** - the RKE2 container images for the core components, the configured CNI plugins, and the configured ingress controller.
* **Helm charts** - every configured Helm chart is pulled during customization and embedded into the built image.
* **Container images** - all container images specified and detected during customization time from:
  * templating every Helm chart with the respective settings and values and extracting the container images from the template,
  * collecting every image from each Kubernetes manifest,
  * images explicitly listed under `embeddedRegistry.containerImages` in `kubernetes/cluster.yaml`.

At boot time an embedded registry is started by the `elemental-registry.service` that uses Hauler to serve the container images for the Kubernetes cluster.

Customizing an air-gapped image:

```shell
podman run -it \
  -v <PATH_TO_CONFIG_DIR>:/config \
  -v <PATH_TO_CACHE_DIR>:/cache \
  $ELEMENTAL_IMAGE \
  customize --type <raw/iso> \
  --airgap
```

For requirements, configuration options, building without network access, and limitations, refer to the [Air-gapped Deployments](airgapped-deployments.md) guide.

## Booting a customized image

> **NOTE:** The below RAM and vCPU resources are just reference values, feel free to tweak them based on what your environment needs.

The customized image can be booted as any other regular image. Below you can find an example of how this can be done by using Libvirt to setup a virtual machine from a customized image that has a static network configured for machines with the `FE:C4:05:42:8B:01` MAC address.

* RAW disk image:

   ```shell
   virt-install --name customized-raw \
               --ram 16000 \
               --vcpus 10 \
               --disk path="<customized-image-path>",format=raw \
               --osinfo detect=on,name=sle-unknown \
               --graphics none \
               --console pty,target_type=serial \
               --network network=default,model=virtio,mac=FE:C4:05:42:8B:01 \
               --virt-type kvm \
               --import \
               --boot uefi
   ```

* ISO media:

   * Create an empty `disk.img` disk image that will be used as a storage device:

     ```shell
     truncate -s 20G disk.img
     ```

   * Boot a VM using the previously created resources, namely the `customized.iso`, `disk.img` and local EFI store:

    ```shell
    virt-install --name customized-iso \
                --ram 16000 \
                --vcpus 10 \
                --import \
                --disk path=disk.img,format=raw \
                --cdrom "customized.iso" \
                --boot uefi \
                --graphics none \
                --console pty,target_type=serial \
                --network network=default,model=virtio,mac=FE:C4:05:42:8B:01 \
                --osinfo detect=on,name=sle-unknown \
                --virt-type kvm
    ```

   The installation starts automatically once the ISO has booted. The first virtual terminal shows the system journal with the installation progress, and a root shell is available on the second virtual terminal (`Alt+F2`) and on the serial console.

* RAM disk ISO:

   No disk is needed. Give the VM enough memory for the operating system plus the RAM disk usage, attach the ISO as a CD-ROM
   device that stays attached across reboots and pin the SMBIOS UUID, as it identifies the node towards the Kubernetes cluster:

    ```shell
    virt-install --name customized-ramdisk \
                --ram 24000 \
                --vcpus 10 \
                --uuid "$(uuidgen)" \
                --import \
                --disk path="customized.iso",device=cdrom,bus=sata,readonly=on \
                --boot uefi \
                --graphics none \
                --console pty,target_type=serial \
                --network network=default,model=virtio,mac=FE:C4:05:42:8B:01 \
                --osinfo detect=on,name=sle-unknown \
                --virt-type kvm
    ```

   The `elemental-ramdisk-install` service shows the installation progress on the console before the system boots.
