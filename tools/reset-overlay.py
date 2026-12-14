#!/usr/bin/env python3
"""Reset the writable data of a verified, already-flashed UZ801 v3 via EDL."""
import argparse
import hashlib
import os
from pathlib import Path
import sys
import tempfile

BOOT = (6338828, "1e59e780357ff02a38edfd6cfae0d047c73de07d190b44846585eeebceed0726")
ROOT = (10339492, "8885d132ffc811bee081f6a5b5e6b1a93d5c134f80993be1310b5edfb8b20bfd")
RADIO = {
    "fsc": 1024, "fsg": 1572864, "modemst1": 1572864, "modemst2": 1572864,
    "modem": 67108864, "persist": 33554432, "sec": 16384,
}
SECTOR = 512
OVERLAY_START = 0x12A04400 // SECTOR


def digest(data):
    return hashlib.sha256(data).hexdigest()


def block(firehose, start, sectors):
    reply = firehose.cmd_read_buffer(0, start, sectors, False)
    if not reply.resp or len(reply.data) != sectors * SECTOR:
        raise RuntimeError("EDL sector read failed")
    return reply.data


def blank(data):
    return data == bytes(len(data)) or data == b"\xff" * len(data)


def reset(args):
    sys.path.insert(0, str(args.edl.resolve()))
    os.chdir(args.edl)
    sys.argv = ["edl.py", "printgpt", "--memory=emmc"]
    import edl

    client = edl.main(edl.args)
    try:
        if client.run() != 0 or client.fh is None:
            raise RuntimeError("EDL handshake failed")
        opts = client.parse_option(edl.args)
        fh = client.fh.firehose
        if int(fh.cfg.SECTOR_SIZE_IN_BYTES) != SECTOR:
            raise RuntimeError("Unexpected eMMC sector size")
        _, gpt = fh.get_gpt(0, 0, 0, 0)
        if gpt is None:
            raise RuntimeError("Cannot read GPT")
        parts = gpt.partentries
        for name, size in {**RADIO, "boot": 64 << 20, "rootfs": 128 << 20}.items():
            if name not in parts or parts[name].sectors * SECTOR != size:
                raise RuntimeError(f"Unexpected {name} partition geometry")
        overlay = parts.get("rootfs_data")
        if overlay is None or overlay.sector != OVERLAY_START:
            raise RuntimeError("Unexpected rootfs_data partition start")
        overlay_end = overlay.sector + overlay.sectors
        if not 3 * 1024**3 <= overlay.sectors * SECTOR < 4 * 1024**3:
            raise RuntimeError("Unrecognized rootfs_data size; review the GPT")
        if overlay_end > gpt.header.last_usable_lba + 1 or any(
            p.sector + p.sectors > overlay.sector
            for name, p in parts.items()
            if name != "rootfs_data"
        ):
            raise RuntimeError("Writable partition overlaps a protected range")
        boot, root = parts["boot"], parts["rootfs"]
        if boot.sector + boot.sectors != root.sector or root.sector + root.sectors != overlay.sector:
            raise RuntimeError("Boot, rootfs and overlay partition boundaries differ")
        for name, (size, expected) in (("boot", BOOT), ("rootfs", ROOT)):
            actual = digest(block(fh, parts[name].sector, (size + SECTOR - 1) // SECTOR)[:size])
            if actual != expected:
                raise RuntimeError(f"{name} is not the supported UZ801 v3 release")
        print(f"Verified firmware and GPT. Writable overlay: {overlay.sectors * SECTOR:,} bytes.")
        if not args.apply:
            print("Read-only inspection complete. No flash was written.")
            return

        backup = args.backup.resolve()
        manifest = dict(
            (line.split()[1], line.split()[0])
            for line in (backup / "sha256sums").read_text().splitlines()
        )
        for name, size in RADIO.items():
            filename = f"{name}.bin"
            p = backup / filename
            if p.stat().st_size != size:
                raise RuntimeError(f"Backup size mismatch: {filename}")
            with p.open("rb") as f:
                if hashlib.file_digest(f, "sha256").hexdigest() != manifest[filename]:
                    raise RuntimeError(f"Backup checksum mismatch: {filename}")
        for name in ("fsg", "modemst1"):
            part = parts[name]
            if digest(block(fh, part.sector, part.sectors)) != manifest[name + ".bin"]:
                raise RuntimeError("Connected device does not match the calibration backup")

        start, count = overlay.sector, overlay.sectors
        check_sectors = 16
        check_starts = (start, start + count // 2, start + count - check_sectors)
        erased = fh.cmd_erase(0, start, count)
        if not erased or not all(blank(block(fh, address, check_sectors)) for address in check_starts):
            print("Native erase did not verify. Overwriting the full writable partition with zeros.", flush=True)
            with tempfile.TemporaryDirectory(prefix="foodshop-zero-") as tmp:
                zero = Path(tmp) / "zeros.img"
                with zero.open("wb") as f:
                    f.truncate(count * SECTOR)
                if not fh.cmd_program(0, start, str(zero)):
                    raise RuntimeError("Overlay overwrite failed")
            if not all(block(fh, address, check_sectors) == bytes(check_sectors * SECTOR)
                       for address in check_starts):
                raise RuntimeError("Overlay overwrite failed sampled readback")
        print("Overlay cleared and sampled readback verified. Resetting the unit.", flush=True)
        if not fh.cmd_reset():
            raise RuntimeError("Reset failed after overlay clear; power-cycle manually")
    finally:
        if client.cdc is not None:
            client.cdc.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--edl", type=lambda value: Path(value).resolve(), required=True,
                        help="directory of the tested bkerler/edl checkout")
    parser.add_argument("--backup", type=lambda value: Path(value).resolve(),
                        help="private, verified per-unit backup directory with sha256sums")
    parser.add_argument("--apply", action="store_true", help="clear rootfs_data after all guards pass")
    args = parser.parse_args()
    if args.apply and args.backup is None:
        parser.error("--apply requires --backup")
    os.umask(0o077)
    reset(args)


if __name__ == "__main__":
    main()
