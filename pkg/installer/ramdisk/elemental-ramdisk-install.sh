#!/bin/bash
# Installs the OS from the live ISO into a RAM backed disk from within the
# initrd, so the rest of the boot proceeds exactly like a regular disk boot
# (root=LABEL=SYSTEM, x-initrd mounts, firstboot-detect, Ignition, Combustion
# and Catalyst).
#
# Kernel command line parameters:
#   elm.ramdisk=<size>          size of the RAM disk, e.g. 16384M (K/M/G/T suffix)
#   elm.ramdisk.isolabel=<lbl>  filesystem label of the ISO (default: LIVE)
#   elm.ramdisk.url=<url>       fetch the ISO from the network instead (netboot),
#                               http(s):// URLs are downloaded into RAM for the
#                               installation, nfs://<host>/<path> URLs are mounted.
#                               The network is configured with DHCP, or with the
#                               ip= parameters if any, only for fetching the ISO.
#   elm.ramdisk.debug           run the installation with debug output
#   elm.ramdisk.shell           drop to a shell before installing
#
# The service runs this script twice: first with --prepare-disk in the initrd
# mount namespace to create the RAM disk, then without arguments in a private
# mount namespace (PrivateMounts=yes) to install into it. Keeping the mounts
# of the installer environment private makes sure no other mount namespace in
# the initrd (e.g. sandboxed services like systemd-udevd or NetworkManager)
# holds a copy of them, which would keep the ISO busy after the installation.
#
# Only tools available in the stock initrd are used here (no truncate, seq,
# sync, tee, dirname, head, sort); anything else is executed from within the OS
# squashfs image.
set -euo pipefail

log() { echo "elemental-ramdisk: $*"; }
die() { log "ERROR: $*"; exit 1; }

getarg() {
    local arg
    for arg in $(< /proc/cmdline); do
        case "$arg" in
            "$1="*) echo "${arg#*=}"; return 0 ;;
            "$1")   echo "1"; return 0 ;;
        esac
    done
    return 1
}

# Converts sizes like 512M, 16G or 1T into MiB
to_mib() {
    local v="$1" n unit
    n="${v%[KkMmGgTt]}"
    unit="${v#"$n"}"
    [[ "$n" =~ ^[0-9]+$ ]] || return 1
    case "$unit" in
        K|k) echo $(( (n + 1023) / 1024 )) ;;
        ""|M|m) echo "$n" ;;
        G|g) echo $(( n * 1024 )) ;;
        T|t) echo $(( n * 1024 * 1024 )) ;;
        *) return 1 ;;
    esac
}

SIZE="$(getarg elm.ramdisk)" || die "elm.ramdisk=<size> not set"
SIZE_MIB="$(to_mib "$SIZE")" || die "invalid elm.ramdisk size '$SIZE'"
ISO_LABEL="$(getarg elm.ramdisk.isolabel || echo LIVE)"
ISO_URL="$(getarg elm.ramdisk.url || true)"
ROOT_DEV="$(getarg root || true)"

LIVE=/run/initramfs/live          # path the ISO install description refers to
DESC="$LIVE/Install/install.yaml"
WORK=/run/elemental
SQUASH="$WORK/squashfs"           # read-only OS image
ROOTRW="$WORK/rootrw"             # tmpfs holding the writable layer of the chroot
ROOT="$WORK/root"                 # writable overlay of the OS image to run elemental3ctl
RAMDISK="$WORK/ramdisk"           # tmpfs holding the disk image, stays for the system lifetime
DISK_REF="$WORK/ramdisk.dev"      # loop device of the RAM disk, set by --prepare-disk
FETCH="$WORK/fetch"               # downloaded ISO (tmpfs) or NFS mount, netboot only
ISO_LOOP=""
DOWNLOADED=""
NET_UP=""
NM_RUN=/run/NetworkManager

if [ "${1:-}" = "--prepare-disk" ]; then
    modprobe loop 2> /dev/null || true
    mkdir -p "$RAMDISK"
    log "Creating ${SIZE_MIB}MiB RAM disk"
    mount -t tmpfs -o "size=${SIZE_MIB}m,mode=0700" elemental-ramdisk "$RAMDISK"
    # Sparse file, pages are only allocated as data is written
    dd if=/dev/null of="$RAMDISK/disk.img" bs=1M count=0 seek="$SIZE_MIB" 2> /dev/null
    DISK="$(losetup -f --show -P "$RAMDISK/disk.img")"
    echo "$DISK" > "$DISK_REF"
    log "RAM disk attached at $DISK"
    exit 0
fi

SECONDS=0
DISK="$(< "$DISK_REF")" || die "RAM disk not prepared"
[ -b "$DISK" ] || die "RAM disk $DISK is not a block device"

modprobe -a squashfs overlay isofs sr_mod cdrom 2> /dev/null || true

mkdir -p "$LIVE" "$SQUASH" "$ROOTRW" "$ROOT" "$FETCH"

# Brings up a temporary network to fetch the ISO. The initrd starts its own
# network only once the root device is known, so Ignition and Catalyst can
# configure it first, which is too late here: the root device is what is being
# installed. NetworkManager configures the network once and quits, and
# net_down() reverts it, so the rest of the boot is not affected.
NM_BEFORE=()
ADDR_BEFORE=""

# Lists the files NetworkManager keeps at runtime (a shallow tree)
nm_run_files() {
    local f
    shopt -s nullglob dotglob
    for f in "$NM_RUN"/* "$NM_RUN"/*/* "$NM_RUN"/*/*/*; do
        [ -d "$f" ] || echo "$f"
    done
    shopt -u nullglob dotglob
}

net_up() {
    local tmp="$WORK/net" f
    [ -n "$NET_UP" ] && return 0
    NM_BEFORE=()
    while IFS= read -r f; do NM_BEFORE+=("$f"); done < <(nm_run_files)
    ADDR_BEFORE="$(ip -o addr show scope global 2> /dev/null | cut -d' ' -f2 | tr '\n' ' ')"

    mkdir -p "$tmp/conn" "$tmp/initrd" "$tmp/conf" "$NM_RUN/system-connections"
    if ! getarg ip > /dev/null; then
        # No ip= parameters, configure all interfaces with DHCP
        /usr/libexec/nm-initrd-generator -c "$tmp/conn" -i "$tmp/initrd" -r "$tmp/conf" -- ip=dhcp
        for f in "$tmp"/conn/*.nmconnection; do
            [ -f "$f" ] && cp "$f" "$NM_RUN/system-connections/elemental-ramdisk-${f##*/}"
        done
        chmod 0600 "$NM_RUN"/system-connections/elemental-ramdisk-* 2> /dev/null
    fi
    rm -rf "$tmp"
    NET_UP=1
}

# Runs NetworkManager once to configure the network, unless it is up already
net_configure() {
    ip -o addr show scope global 2> /dev/null | grep -q . && return 0
    log "Configuring the network to fetch the ISO"
    NM_CONFIG_ENABLE_TAG=initrd /usr/sbin/NetworkManager --configure-and-quit=initrd --no-daemon \
        || log "WARNING: NetworkManager failed to configure the network"
}

# Reverts the temporary network: addresses configured by it and any file
# NetworkManager or net_up() created at runtime.
net_down() {
    local dev f k known
    [ -n "$NET_UP" ] || return 0
    NET_UP=""
    for dev in $(ip -o link show 2> /dev/null | cut -d: -f2 | tr -d ' ' | cut -d@ -f1); do
        [ "$dev" = lo ] && continue
        [[ " $ADDR_BEFORE " == *" $dev "* ]] && continue
        ip addr flush dev "$dev" scope global 2> /dev/null
    done
    while IFS= read -r f; do
        known=""
        for k in "${NM_BEFORE[@]}"; do
            [ "$k" = "$f" ] && { known=1; break; }
        done
        [ -n "$known" ] || rm -f "$f"
    done < <(nm_run_files)
    log "Temporary network removed"
}

# Mounts the ISO fetched from the network, it is only needed for the
# installation and released afterwards.
mount_iso_url() {
    local iso="$FETCH/image.iso" nfs_target nfs_host nfs_path nfs_dir
    net_up
    case "$ISO_URL" in
        http://*|https://*)
            mount -t tmpfs -o mode=0700 elemental-fetch "$FETCH"
            for ((i = 1; i <= 60; i++)); do
                net_configure
                log "Downloading ISO from $ISO_URL (attempt $i)"
                curl --fail --location --silent --show-error --connect-timeout 30 \
                    --output "$iso" "$ISO_URL" && break
                rm -f "$iso"
                sleep 5
            done
            [ -s "$iso" ] || die "could not download the ISO from $ISO_URL"
            DOWNLOADED="$iso"
            net_down
            ;;
        nfs://*)
            # nfs://<host>/<path>/<file>.iso, the directory holding the ISO is mounted
            nfs_target="${ISO_URL#nfs://}"
            nfs_host="${nfs_target%%/*}"
            nfs_path="/${nfs_target#*/}"
            nfs_dir="${nfs_path%/*}"
            [ -n "$nfs_dir" ] || nfs_dir=/
            modprobe nfs 2> /dev/null || true
            for ((i = 1; i <= 60; i++)); do
                net_configure
                log "Mounting ${nfs_host}:${nfs_dir} (attempt $i)"
                mount -t nfs -o ro,nolock "${nfs_host}:${nfs_dir}" "$FETCH" && break
                sleep 5
            done
            iso="$FETCH/${nfs_path##*/}"
            [ -f "$iso" ] || die "could not mount the ISO from $ISO_URL"
            ;;
        *)
            die "unsupported elm.ramdisk.url '$ISO_URL', use http(s):// or nfs://"
            ;;
    esac
    ISO_LOOP="$(losetup -f --show -r "$iso")"
    log "Mounting ISO $ISO_URL at $LIVE"
    mount -t iso9660 -o ro "$ISO_LOOP" "$LIVE"
}

# Mounts the ISO from the optical or virtual media it was booted from
mount_iso_label() {
    log "Waiting for /dev/disk/by-label/${ISO_LABEL}"
    for ((i = 0; i < 300; i++)); do
        [ -e "/dev/disk/by-label/${ISO_LABEL}" ] && break
        udevadm settle --timeout=1 || true
        sleep 1
    done
    [ -e "/dev/disk/by-label/${ISO_LABEL}" ] || die "ISO with label '${ISO_LABEL}' not found"

    log "Mounting ISO $(readlink -f "/dev/disk/by-label/${ISO_LABEL}") at $LIVE"
    mount -o ro "/dev/disk/by-label/${ISO_LABEL}" "$LIVE"
}

if [ -n "$ISO_URL" ]; then
    mount_iso_url
else
    mount_iso_label
fi
[ -f "$LIVE/LiveOS/squashfs.img" ] || die "no LiveOS/squashfs.img in ISO"
[ -f "$DESC" ] || die "no install description at $DESC"

log "Mounting OS squashfs image"
SQ_LOOP="$(losetup -f --show -r "$LIVE/LiveOS/squashfs.img")"
mount -t squashfs -o ro "$SQ_LOOP" "$SQUASH"

# Writable chroot of the OS image, so elemental3ctl and all its tooling
# (systemd-repart, mkfs, snapper, rsync, setfiles, grub2) run unmodified.
mount -t tmpfs -o size=2G,mode=0755 elemental-rootrw "$ROOTRW"
mkdir -p "$ROOTRW/upper" "$ROOTRW/work"
mount -t overlay elemental-root \
    -o "lowerdir=$SQUASH,upperdir=$ROOTRW/upper,workdir=$ROOTRW/work" "$ROOT"

# rslave: unmounting the chroot binds later must not propagate back and
# unmount the initrd's own /dev, /sys/fs/cgroup, etc. (shared propagation)
mount --rbind /dev "$ROOT/dev"
mount --make-rslave "$ROOT/dev"
mount --rbind /sys "$ROOT/sys"
mount --make-rslave "$ROOT/sys"
mount -t proc proc "$ROOT/proc"
mkdir -p "$ROOT/run/udev" "$ROOT$LIVE"
mount --bind /run/udev "$ROOT/run/udev"
mount --bind "$LIVE" "$ROOT$LIVE"

if getarg elm.ramdisk.shell > /dev/null; then
    log "elm.ramdisk.shell set, the installer chroot is at $ROOT, exit the shell to continue"
    /bin/bash || true
fi

DEBUG=()
getarg elm.ramdisk.debug > /dev/null && DEBUG=(--debug)

log "Installing the OS into $DISK"
chroot "$ROOT" /usr/bin/elemental3ctl "${DEBUG[@]}" install --description "$DESC" --target "$DISK"
chroot "$ROOT" /usr/bin/sync

# Best effort from here on: the installation is done, a leftover mount of the
# installer environment must not fail the boot.
set +e
log "Cleaning up the installer environment"

# Prints the loop devices backed by a file of the ISO, except the given ones.
# The backing file path is resolved from the initrd root, so loop devices set
# up from within the chroot report it below $ROOT.
iso_loops() {
    local f dev back
    for f in /sys/block/loop*/loop/backing_file; do
        [ -r "$f" ] || continue
        back="$(< "$f")" 2> /dev/null || continue
        case "$back" in
            "$LIVE"/*|*"$LIVE"/*) ;;
            *) continue ;;
        esac
        # /sys/block/<loop>/loop/backing_file -> /dev/<loop>
        dev="${f#/sys/block/}"
        dev="/dev/${dev%%/*}"
        [[ " $* " == *" $dev "* ]] || echo "$dev"
    done
}

# Waits for loop devices backed by ISO files (but the given ones) to be
# released and detaches any leftover. Autoclear loop devices, as created by
# 'mount -o loop' during the installation, detach asynchronously once the
# last user (e.g. udev probing them) closed them, and keep the ISO busy until
# then, which would make unmounting it fail.
release_iso_loops() {
    local loops dev
    udevadm settle --timeout=30
    for ((i = 0; i < 100; i++)); do
        loops="$(iso_loops "$@")"
        [ -z "$loops" ] && return 0
        sleep 0.1
    done
    for dev in $loops; do
        log "WARNING: detaching leftover loop device $dev"
        losetup -d "$dev"
    done
    udevadm settle --timeout=30
    for ((i = 0; i < 50; i++)); do
        [ -z "$(iso_loops "$@")" ] && return 0
        sleep 0.1
    done
    log "WARNING: loop devices still using the ISO: $(iso_loops "$@" | tr '\n' ' ')"
    return 1
}

cleanup_umount() {
    umount "$@" 2> /dev/null && return 0
    log "WARNING: umount $* failed, retrying lazily"
    umount -l "$@" || log "WARNING: lazy umount $* failed"
}

# Loop devices set up during the installation hold the ISO through the bind
# mount in the chroot, so wait for them before unmounting it.
release_iso_loops "$SQ_LOOP"
cleanup_umount -R "$ROOT"
cleanup_umount "$ROOTRW"
cleanup_umount "$SQUASH"
losetup -d "$SQ_LOOP" || log "WARNING: could not detach $SQ_LOOP"
release_iso_loops

# Unmounting the ISO frees the optical or virtual media and also prevents
# catalyst-live-setup.service from running any live setup script on the
# deployed system.
cleanup_umount "$LIVE"
if [ -n "$ISO_LOOP" ]; then
    losetup -d "$ISO_LOOP" || log "WARNING: could not detach $ISO_LOOP"
    for ((i = 0; i < 50; i++)); do
        [ -z "$(cat "/sys/block/${ISO_LOOP#/dev/}/loop/backing_file" 2> /dev/null)" ] && break
        sleep 0.1
    done
    # Releases the memory used by a downloaded ISO
    [ -n "$DOWNLOADED" ] && rm -f "$DOWNLOADED"
    cleanup_umount "$FETCH"
fi
net_down
findmnt -rn -o TARGET | grep "^$WORK/\(root\|rootrw\|squashfs\)" | sed 's/^/elemental-ramdisk: WARNING: still mounted: /'

udevadm trigger --subsystem-match=block --action=change
udevadm settle --timeout=60

log "Partitions on $DISK:"
lsblk -o NAME,SIZE,FSTYPE,LABEL "$DISK"
case "$ROOT_DEV" in
    LABEL=*)
        [ -e "/dev/disk/by-label/${ROOT_DEV#LABEL=}" ] || log "WARNING: root device $ROOT_DEV not present"
        ;;
esac

# The initrd finds the root, EFI and configuration partitions by label. A local disk with
# the same labels (e.g. an operating system installed there before) must not be picked
# instead of the RAM disk, the udev rules shipped with this script take care of it.
# Never boot whatever else carries those labels.
while read -r label; do
    [ -n "$label" ] || continue
    dev="$(readlink -f "/dev/disk/by-label/$label" 2> /dev/null)" || dev=""
    case "$dev" in
        "$DISK"p*) ;;
        "") log "WARNING: no device found for label '$label'" ;;
        *) die "label '$label' points to $dev instead of $DISK, another device carries the same label" ;;
    esac
done < <(lsblk -rno LABEL "$DISK")

log "RAM disk installation completed in ${SECONDS}s"
exit 0
