#!/usr/bin/env python3
"""Provision a clean OpenWrt UZ801 v3 with a new Foodshop identity."""
import argparse
import base64
import hashlib
import io
import json
import os
from pathlib import Path
import re
import secrets
import shlex
import socket
import subprocess
import tarfile
import tempfile
import time

REPO = Path(__file__).resolve().parents[1]
EXPECTED_BOARD = "yiming,uz801-v3"
SRV_HOST = "srv.us"
SRV_KEY_FINGERPRINT = "SHA256:oG4TmU4TFvLkEOWN80+x+ITOMfFRyusJ1IC7ZBYAKTM"
LABEL = re.compile(r"^[A-Za-z0-9][A-Za-z0-9 -]{0,23}$")


def run(args, *, data=None, capture=True, timeout=30, env=None):
    return subprocess.run(args, input=data, check=True, capture_output=capture,
                          timeout=timeout, cwd=REPO, env=env).stdout


def ssh_base(args, out, *, managed=False):
    target = args.target if not managed else "192.168.77.1"
    known = out / ("known_hosts" if managed else "bootstrap_hosts")
    opts = ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=7",
            "-o", f"UserKnownHostsFile={known}",
            "-o", "StrictHostKeyChecking=" + ("yes" if managed else "accept-new")]
    if managed:
        opts += ["-o", "HostKeyAlias=mifi-management", "-o", "IdentitiesOnly=yes",
                 "-i", str(out / "management")]
        if args.remote:
            target = (out / "remote-host").read_text().strip()
            if not re.fullmatch(r"[a-z2-7]{26}\.srv\.us", target):
                raise ValueError("Invalid management tunnel hostname")
            opts += ["-o", "ProxyCommand=openssl s_client -quiet -connect %h:443 "
                     "-servername %h -verify_hostname %h -verify_return_error"]
    elif args.identity:
        opts += ["-o", "IdentitiesOnly=yes", "-i", str(args.identity)]
    if not managed and args.usb_interface:
        if not re.fullmatch(r"en[0-9]+", args.usb_interface):
            raise ValueError("--usb-interface must be a macOS Ethernet interface such as en20")
        opts += ["-o", f"ProxyCommand=/usr/bin/nc -b {args.usb_interface} -w 5 %h %p"]
    return opts + [f"root@{target}"]


def endpoint(key, port):
    raw = base64.b64decode(key.split()[1])
    part = hashlib.sha256(raw+b"\0"+str(port).encode()).digest()[:16]
    return base64.b32encode(part).decode().lower().rstrip("=") + "." + SRV_HOST


def provider_key():
    ipv4 = socket.getaddrinfo(SRV_HOST, 22, socket.AF_INET, socket.SOCK_STREAM)[0][4][0]
    rows = run(["ssh-keyscan", "-4", "-T", "7", "-t", "ed25519", ipv4]).decode().splitlines()
    for row in rows:
        fields = row.split()
        if len(fields) != 3 or fields[1] != "ssh-ed25519":
            continue
        fingerprint = "SHA256:" + base64.b64encode(
            hashlib.sha256(base64.b64decode(fields[2])).digest()).decode().rstrip("=")
        if fingerprint == SRV_KEY_FINGERPRINT:
            return ipv4, f"{ipv4} {fields[1]} {fields[2]}\n"
    raise RuntimeError("srv.us host key did not match the pinned fingerprint")


def pack(paths, data):
    stream = io.BytesIO()
    mode = "w:gz"
    with tarfile.open(fileobj=stream, mode=mode) as archive:
        for name, path in paths.items():
            content = path.read_bytes()
            entry = tarfile.TarInfo(name)
            entry.mode, entry.size = 0o755 if name != "Thai.ttf" else 0o644, len(content)
            archive.addfile(entry, io.BytesIO(content))
        for name, content in data.items():
            entry = tarfile.TarInfo(name)
            entry.mode, entry.size = 0o600, len(content)
            archive.addfile(entry, io.BytesIO(content))
    return stream.getvalue()


CHECK = r'''set -eu
test ! -e /etc/foodshop/admin.hash || {
    echo 'Foodshop is already provisioned. Refusing to overwrite its identity.' >&2; exit 1;
}
ubus call system board
'''

INSTALL = r'''set -eu
umask 077
stage="$(mktemp -d /tmp/foodshop.XXXXXX)"
trap 'rm -rf "$stage"' EXIT
tar -xz -C "$stage"
mkdir -p /etc/foodshop/.ssh /etc/dropbear
for f in foodshop foodshop-tunnel foodshop-usb-host foodshop-led-status foodshop-ap-setup; do
    if [ "$f" = foodshop ]; then dest=/usr/bin; else dest=/usr/libexec; fi
    cp "$stage/$f" "$dest/$f"
    chmod 0755 "$dest/$f"
done
for f in foodshop-init foodshop-leds; do
    name="$f"
    [ "$f" != foodshop-init ] || name=foodshop
    cp "$stage/$f" "/etc/init.d/$name"
    chmod 0755 "/etc/init.d/$name"
done
cp "$stage/Thai.ttf" "$stage/wifi-ssid" "$stage/wifi-key" "$stage/tunnel-host" /etc/foodshop/
cp "$stage/provider_known_hosts" /etc/foodshop/.ssh/known_hosts
cat "$stage/management.pub" >> /etc/dropbear/authorized_keys
chmod 0600 /etc/dropbear/authorized_keys
dropbearkey -t ed25519 -f /etc/foodshop/tunnel.key >/dev/null
dropbearkey -y -f /etc/foodshop/tunnel.key | grep '^ssh-ed25519 '
dropbearkey -y -f /etc/dropbear/dropbear_ed25519_host_key | grep '^ssh-ed25519 '
'''


def install_sim_enable(ssh):
    with tempfile.TemporaryDirectory(prefix="foodshop-sim-") as tmp:
        binary = Path(tmp) / "foodshop-sim-enable"
        env = os.environ | {"GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0"}
        run(["go", "build", "-buildvcs=false", "-trimpath", "-o", str(binary), "./cmd/sim-enable"],
            capture=False, timeout=120, env=env)
        payload = pack({"foodshop-sim-enable": binary, "sim-enable": REPO / "openwrt/sim-enable"}, {})
        run(ssh + [r'''set -eu
stage="$(mktemp -d /tmp/foodshop-sim.XXXXXX)"
trap 'rm -rf "$stage"' EXIT
tar -xz -C "$stage"
cp "$stage/foodshop-sim-enable" /usr/bin/foodshop-sim-enable
cp "$stage/sim-enable" /etc/init.d/sim-enable
chmod 0755 /usr/bin/foodshop-sim-enable /etc/init.d/sim-enable
/etc/init.d/sim-enable enable
/etc/init.d/sim-enable start
/etc/init.d/modemmanager restart
'''], data=payload)
    print("Enabled the documented UZ801 v3 SIM GPIO workaround. Waiting for the modem.", flush=True)


def install(args):
    out = args.out.resolve()
    if out.exists() and any(p.name != "bootstrap_hosts" for p in out.iterdir()):
        raise RuntimeError("Use an empty output directory for a fresh device")
    out.mkdir(parents=True, exist_ok=True)
    out.chmod(0o700)
    ssh = ssh_base(args, out)
    board = json.loads(run(ssh + [CHECK]))
    if board.get("board_name") != EXPECTED_BOARD:
        raise RuntimeError(f"Unsupported board: {board.get('board_name')}")
    if run(ssh + ["uname -m"]).strip() != b"aarch64":
        raise RuntimeError("Unsupported Linux architecture")
    if args.sim_enable:
        install_sim_enable(ssh)
    for _ in range(24 if args.sim_enable else 12):
        try:
            run(ssh + ["test -d /sys/class/ieee80211/phy0 && ip -4 route show default | grep -q ' dev wwan'"])
            break
        except subprocess.CalledProcessError:
            time.sleep(3)
    else:
        raise RuntimeError("OpenWrt did not bring up both Wi-Fi and the SIM route; fix radio or SIM setup before provisioning")
    print("Verified board, local SSH, Wi-Fi hardware and cellular route.", flush=True)
    address, pin = provider_key()
    if not re.fullmatch(r"(?:[0-9]{1,3}\.){3}[0-9]{1,3}", address):
        raise RuntimeError("Invalid provider IPv4 address")
    run(ssh + [f"ip -4 route get {shlex.quote(address)} | grep -q ' dev wwan'"])

    wifi = secrets.token_hex(9)
    admin = wifi
    for name, value in (("admin-password", admin), ("wifi-ssid", args.ssid), ("wifi-key", wifi)):
        (out / name).write_text(value + "\n")
    run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "foodshop-management",
         "-f", str(out / "management")])
    with tempfile.TemporaryDirectory(prefix="foodshop-build-") as tmp:
        binary = Path(tmp) / "foodshop"
        env = os.environ | {"GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0"}
        run(["go", "build", "-buildvcs=false", "-trimpath", "-o", str(binary), "."],
            capture=False, timeout=120, env=env)
        source = {
            "foodshop": binary, "Thai.ttf": REPO / "assets/Thai.ttf",
            "foodshop-init": REPO / "openwrt/foodshop",
        }
        for name in ("foodshop-tunnel", "foodshop-usb-host", "foodshop-leds",
                     "foodshop-led-status", "foodshop-ap-setup"):
            source[name] = REPO / "openwrt" / name
        payload = pack(source, {
            "wifi-ssid": (args.ssid + "\n").encode(),
            "wifi-key": (wifi + "\n").encode(),
            "tunnel-host": (address + "\n").encode(),
            "provider_known_hosts": pin.encode(),
            "management.pub": (out / "management.pub").read_bytes(),
        })
        keys = run(ssh + [INSTALL], data=payload, timeout=45).decode().splitlines()
        keys = [line for line in keys if line.startswith("ssh-ed25519 ")]
        if len(keys) != 2:
            raise RuntimeError("Device did not return both public keys")

    public = endpoint(keys[0], 1)
    remote = endpoint(keys[0], 2)
    (out / "public-url").write_text(f"https://{public}/\n")
    (out / "remote-host").write_text(remote + "\n")
    (out / "known_hosts").write_text("mifi-management " + " ".join(keys[1].split()[:2]) + "\n")
    # Verify the new management identity before disabling password access.
    verify = ssh[:-1] + ["-o", "IdentitiesOnly=yes", "-i", str(out / "management"), ssh[-1]]
    run(verify + ["true"])
    run(verify + ["umask 077; /usr/bin/foodshop hash > /etc/foodshop/admin.hash"], data=admin.encode())
    configure = f'''set -eu
printf '%s\\n' 'https://{public}/' > /etc/foodshop/public-url
uci set dropbear.main.PasswordAuth=off
uci set dropbear.main.RootPasswordAuth=off
uci commit dropbear
touch /etc/foodshop/tunnel.enabled
{ "touch /etc/foodshop/remote-ssh.enabled" if args.remote_ssh else ":" }
/etc/init.d/foodshop enable
/etc/init.d/foodshop start
wget -qO /dev/null http://127.0.0.1:8080/
'''
    run(verify + [configure])
    expected = [f"1: https://{public}/"]
    if args.remote_ssh:
        expected.append(f"2: https://{remote}/")
    for _ in range(15):
        log = run(verify + ["logread | grep foodshop-tunnel || true"]).decode(errors="replace")
        if all(line in log for line in expected):
            break
        time.sleep(2)
    else:
        raise RuntimeError("srv.us did not announce the expected endpoints")

    # Keep Dropbear available until the new key and public endpoint are verified.
    launch = (
        "ubus call service add "
        + shlex.quote(json.dumps({"name": "foodshop-ap-switch", "instances": {"apply": {
            "command": ["/bin/sh", "-c",
                        "/etc/init.d/dropbear restart; exec /usr/libexec/foodshop-ap-setup"],
            "stdout": True, "stderr": True}}}))
    )
    run(verify + [launch])
    print(f"Menu: https://{public}/")
    print(f"Maintenance Wi-Fi: {args.ssid} (password in {out / 'wifi-key'})")
    print(f"Admin login shares the maintenance Wi-Fi password (in {out / 'admin-password'})")
    print("Factory LED triggers retained. Enable foodshop-leds only after checking the board's LED mapping.")
    finish_command = f"tools/provision.py finish-usb --out {shlex.quote(str(out))}"
    if args.remote_ssh:
        print(f"Move the printer to the MiFi, then run from your normal internet connection: {finish_command} --remote")
    else:
        print(f"Join the maintenance hotspot, move the printer to the MiFi, then run: {finish_command}")


def finish_usb(args):
    out = args.out.resolve()
    ssh = ssh_base(args, out, managed=True)
    run(ssh + [r'''set -eu
/usr/libexec/foodshop-usb-host
found=0
for i in 1 2 3 4 5; do
    for usb in /sys/bus/usb/devices/*; do
        [ -r "$usb/idVendor" ] && [ -r "$usb/idProduct" ] || continue
        case "$(cat "$usb/idVendor"):$(cat "$usb/idProduct")" in
            0483:070b|0416:5011) found=1 ;;
        esac
    done
    [ "$found" = 0 ] || break
    sleep 1
done
[ "$found" = 1 ] || { echo 'Supported USB printer did not enumerate' >&2; exit 1; }
/etc/init.d/usb-gadget disable
touch /etc/foodshop/host.enabled
sync
'''])
    print("Printer detected. Print both QR codes and a Thai test order, then cold-boot the kit.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    start = sub.add_parser("install", help="install from a working OpenWrt SSH connection")
    start.add_argument("--out", type=Path, required=True, help="private, initially empty per-unit directory")
    start.add_argument("--target", default="192.168.1.1")
    start.add_argument("--usb-interface", help="bind initial SSH to a macOS USB Ethernet interface")
    start.add_argument("--identity", type=Path, help="existing bootstrap SSH identity if needed")
    start.add_argument("--ssid", default="Foodshop-MiFi")
    start.add_argument("--sim-enable", action="store_true",
                       help="hold TLMM GPIO1 high on affected UZ801 v3 units")
    start.add_argument("--remote-ssh", action="store_true", help="also expose key-only SSH")
    finish = sub.add_parser("finish-usb", help="enable persistent printer host mode from the maintenance AP")
    finish.add_argument("--out", type=Path, required=True)
    finish.add_argument("--remote", action="store_true", help="connect through the verified remote SSH tunnel")
    args = parser.parse_args()
    os.umask(0o077)
    if args.action == "install" and not LABEL.fullmatch(args.ssid):
        parser.error("SSID must be 1–24 characters using letters, numbers, spaces or hyphens")
    try:
        (install if args.action == "install" else finish_usb)(args)
    except (OSError, RuntimeError, ValueError, subprocess.SubprocessError) as exc:
        parser.exit(1, f"Provisioning stopped: {exc}\n")


if __name__ == "__main__":
    main()
