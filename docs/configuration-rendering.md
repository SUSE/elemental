# Rendering Configuration as Ignition

`elemental3 customize` builds an image with its configuration embedded. `elemental3 render` takes the same [configuration directory](configuration-directory.md) and writes the configuration out as [Ignition](ignition-integration.md) files instead, without building an image.

This lets one prebuilt image serve many clusters. The image carries the software (the OS, the Kubernetes distribution and the systemd extensions of a release). Each machine receives its cluster configuration at boot, for example as cloud user data.

## When to Use It

Use `render` when the image is built once and reused, and the configuration is only known at deployment time:

* Cloud images published once per release and launched by many users, e.g. from a cloud marketplace.
* Provisioning tools that create the infrastructure first (load balancers, addresses) and only then know the values the configuration needs.

Keep using `customize` alone when every image is built for one cluster, or for [air-gapped deployments](airgapped-deployments.md).

## Requirements

The image the configuration is applied to must:

* Be built from the **same release manifest** as the rendered configuration, with Kubernetes and the same systemd extensions enabled. `render` does not download or install any of them; it only configures them.
* Include the [Ignition platform identifier](https://coreos.github.io/ignition/supported-platforms/) of the platform it boots on in its kernel command line, so that Ignition knows where to fetch the configuration from (see [Deploying Elemental on the Cloud](cloud-enablement.md#preparing-the-image)).

Some configuration is only delivered as image content or on the firstboot configuration partition, which a rendered configuration does not carry:

* **Skipped with a warning:** network configuration in `network/` and custom scripts in `custom/scripts/`. Configure the network through the platform instead, e.g. its DHCP and metadata services.
* **Rejected:** air-gapped configuration (`embeddedRegistry` in `kubernetes/cluster.yaml`). It embeds artifacts into the image; with `render`, machines pull images at boot.

## Usage

```shell
elemental3 render --config-dir <path> --output <dir> \
  --node cp-1:server:init --node cp-2:server --node cp-3:server \
  --node worker-1:agent
```

Or through the Elemental container image:

```shell
podman run -it -v <PATH_TO_CONFIG_DIR>:/config $ELEMENTAL_IMAGE render \
  --output /config/ignition --node cp-1:server:init --node worker-1:agent
```

Each `--node` takes `<hostname>:<server|agent>[:init]`. Without `:init`, the first server initializes the cluster. Nodes can alternatively come from `kubernetes/cluster.yaml`, but not from both.

Without any nodes, only `cluster.ign` is written. It sets no hostname, and Kubernetes defaults to a single-node cluster, so a single machine can boot it as is.

The output directory contains:

* `nodes/<hostname>.ign` - the complete configuration of each node. Pass it to the machine as is, e.g. as AWS user data.
* `cluster.ign` - the configuration shared by all nodes: Kubernetes configuration, Helm charts, manifests, systemd extensions and `butane.yaml`.

Each node file holds the cluster configuration plus the node's own files:

* `/etc/hostname`
* `/var/lib/elemental/runtime.env`, with the node's role (see [runtime.env](cloud-enablement.md#runtimeenv))

Files in `butane.yaml` take precedence over the generated configuration, as they do in an embedded configuration.

> **NOTE:** The rendered files contain secrets such as the cluster token and registry credentials. They are written with `0600` permissions; handle them like any other credential.

Run `elemental3 render -h` for all options.

## Size Limits

Some platforms limit the size of user data, e.g. 16 KiB on AWS. Configurations with many Helm charts or large values files can exceed this. Two options help:

* `--no-file-compression` stores file contents uncompressed, for platforms that accept the whole configuration compressed (e.g. gzipped user data). Compressing the configuration as a whole is usually smaller than compressing each file.
* `--cluster-url <url>` keeps the node files small: instead of embedding the cluster configuration, each node file tells Ignition to fetch `cluster.ign` from `<url>` and verify it against its SHA-512 hash. Upload `cluster.ign` to that URL before the machines boot. It contains secrets, so the URL must only be reachable by the machines, e.g. a pre-signed object storage URL.

## Using Render From Go

The `github.com/suse/elemental/v3/pkg/render` package provides the same functionality as a library, for tools that cannot run the `elemental3` binary, such as a Terraform provider. It accepts the configuration directory either as a path or as in-memory file contents, and returns the rendered configuration instead of writing files:

```go
result, err := render.Render(ctx, render.Options{
	Files: map[string]string{
		"release.yaml":            releaseYAML,
		"kubernetes/cluster.yaml": clusterYAML,
	},
	Nodes: []render.Node{
		{Hostname: "cp-1", Type: render.NodeTypeServer, Init: true},
		{Hostname: "worker-1", Type: render.NodeTypeAgent},
	},
	Platform: "linux/amd64",
})
// result.Nodes["cp-1"] is the user data of cp-1.
```

The library must be the same Elemental version the image was built with, as the release manifest is checked against it.
