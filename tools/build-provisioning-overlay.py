#!/usr/bin/env python3
"""Stage a credential-free Foodshop overlay for an OpenWrt ImageBuilder FILES directory."""
import argparse
import os
from pathlib import Path
import shutil

from provision import REPO, provider_key, run


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--provisioner-key", required=True, type=Path)
    parser.add_argument("--sim-enable", action="store_true")
    parser.add_argument("--leds", action="store_true", help="enable the verified Wi-Fi and LTE LED mapping")
    parser.add_argument("--cut", action="store_true", help="enable for a verified ESC/POS cutter")
    args = parser.parse_args()
    out = args.out.resolve()
    public = args.provisioner_key.read_text().split()
    if len(public) < 2 or public[0] != "ssh-ed25519":
        parser.error("supply an Ed25519 SSH public key")
    run(["ssh-keygen", "-l", "-f", str(args.provisioner_key.resolve())])
    if out.exists() and any(out.iterdir()):
        parser.error("the output directory must be empty")
    address, pin = provider_key()
    env = os.environ | {"GOOS": "linux", "GOARCH": "arm64", "CGO_ENABLED": "0"}

    def stage(destination):
        target = out / destination
        target.parent.mkdir(parents=True, exist_ok=True)
        return target

    def script(name, directory):
        target = stage(f"{directory}/{name}")
        shutil.copyfile(REPO / "openwrt" / name, target)
        target.chmod(0o755)

    def build(package, destination):
        target = stage(destination)
        run(["go", "build", "-buildvcs=false", "-trimpath", "-o", str(target), package],
            capture=False, timeout=120, env=env)

    build(".", "usr/bin/foodshop")
    script("foodshop", "etc/init.d")
    stage("etc/rc.d/S98foodshop").symlink_to("../init.d/foodshop")
    for name in ("foodshop-firstboot", "foodshop-ap-setup", "foodshop-tunnel", "foodshop-usb-host"):
        script(name, "usr/libexec")
    if args.leds:
        script("foodshop-leds", "etc/init.d")
        script("foodshop-led-status", "usr/libexec")
        stage("etc/rc.d/S97foodshop-leds").symlink_to("../init.d/foodshop-leds")
    if args.sim_enable:
        build("./cmd/sim-enable", "usr/bin/foodshop-sim-enable")
        script("sim-enable", "etc/init.d")
        stage("etc/rc.d/S10sim-enable").symlink_to("../init.d/sim-enable")
    shutil.copyfile(REPO / "assets/Thai.ttf", stage("etc/foodshop/Thai.ttf"))
    stage("etc/foodshop/provisioner.pub").write_text(" ".join(public[:2]) + "\n")
    stage("etc/foodshop/tunnel-host").write_text(address + "\n")
    stage("etc/foodshop/.ssh/known_hosts").write_text(pin)
    stage("etc/foodshop/firstboot.pending").touch()
    if args.cut:
        stage("etc/foodshop/printer-cut.enabled").touch()
    print(out)


if __name__ == "__main__":
    main()
