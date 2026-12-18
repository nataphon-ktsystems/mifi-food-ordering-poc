# MiFi food ordering

A single MiFi runs the public menu, password-protected admin page, order store,
and USB print queue. Customers scan the ordering QR, enter their table, and
choose quantities and menu options. The interface defaults to Thai and the
language switch remembers English or Thai on that browser. Menu names and
options display as entered by the operator. The admin sets prices, availability,
and options, sees daily and all-time order value, and can print two slips:
**Scan to order** for customers and **Maintenance Wi-Fi** for the operator.
Sales totals count submitted orders, including orders awaiting printing.
Today uses Thailand time. The kit has no payment or stock tracking flow.

In the admin menu, enter one choice or extra per line as `name | price`.
For example, choices can be `เส้นหมี่ | 0` and `เส้นเล็ก | 0`; an extra can
be `พิเศษ | 10`. Customers can select one choice and one optional extra per
menu line. The extra charge applies to each unit. Submit another order when different units need different selections.

The original demo was verified on a custom OpenWrt 25.12.5 build for
`yiming,uz801-v3` with an ESC/POS printer (`0483:070b`). We tested 4G, both QR
jobs, Thai receipts, automatic USB host mode after reboot, and remote SSH.
The batteryless replacement uses the same firmware target and needs the SIM
GPIO workaround below. Its cold boot, SIM detection and LTE data path were verified. The modified
printer powered the unit, enumerated on USB, and accepted both QR writes and
a Thai test receipt.

## Open the student handoff

The encrypted archive on the current branch is for the replacement kit. Earlier
revisions contain the original demo archive.

Use OpenSSL to decrypt the archive from the repository root. The passphrase is
provided separately by the operator. This example stops if decryption fails
and removes the temporary plaintext tar on exit.

```sh
(
  set -eu
  umask 077
  mkdir -p .handoff-private
  archive="$(mktemp)"
  trap 'rm -f "$archive"' EXIT
  openssl enc -d -aes-256-cbc -pbkdf2 -iter 310000 -md sha256 \
    -in handoff/project-secrets.tar.enc -out "$archive"
  tar -xf "$archive" -C .handoff-private
  chmod 600 .handoff-private/management
)
```

Open the address in `.handoff-private/public-url` and sign in with
`admin-password`. The admin page only asks for the password, which is shared with the
maintenance Wi-Fi. The slip prints the hotspot name, shared password, and
local SSH address. Scan **Join maintenance Wi-Fi** to connect to the hotspot.
Scan **Open admin** to open the public admin page with the password filled in,
then tap **Sign in**. The admin link carries the password in its browser-only
fragment. The page clears it from the address bar and sends the password
only when the operator submits the HTTPS form. The hotspot provides local
maintenance access, so use a phone with mobile data or another internet
connection to open the public admin page. Anyone with a photo of the slip
can sign in. Keep it with the operator.

- On the maintenance Wi-Fi, run `./handoff/ssh-mifi --local`.
- To enable remote maintenance on a device with matching handoff files, join
  its hotspot and run `./handoff/enable-remote-ssh`. It restarts the ordering
  service and restores the previous tunnel settings if the remote SSH
  endpoint does not appear.
- Switch back to your regular internet connection and run
  `./handoff/ssh-mifi true` to verify remote login. The client needs OpenSSH
  and OpenSSL with `-verify_hostname`. It checks both the public TLS
  certificate and the MiFi's pinned SSH host key. The public site uses forward
  1, and remote SSH uses forward 2. [srv.us SSH transport](https://docs.srv.us/non-http.html)

### What is secret?

The handoff archive contains **two distinct secrets**. Three further types of secret
material stay outside it.

| Secret | Where it lives | What it controls |
| --- | --- | --- |
| Shared maintenance Wi-Fi and admin password | Encrypted archive as `wifi-key` and `admin-password`; the device keeps an admin bcrypt hash | Joining maintenance Wi-Fi and using admin tools |
| Management SSH private key | Encrypted archive as `management`; its public half is authorized on the MiFi | Key-only SSH access |
| Archive passphrase | Separate from Git and the archive | Decrypting the handoff secrets |
| srv.us tunnel private key | Device only at `/etc/foodshop/tunnel.key` unless backed up privately | Ownership of the assigned public menu and remote SSH hostnames |
| Dropbear SSH host private key(s) | Device only under `/etc/dropbear/` | Proving the device's SSH identity to the client |

The public SSH key, pinned host key, hotspot name, and endpoint names in the
archive are metadata. The bcrypt hash is sensitive but is derived from the
admin password; it is not a separate login credential. SIM credentials and
same-unit radio backups are outside the handoff.

The archive is an OpenSSL `enc` tar using **salted AES-256-CBC**. **PBKDF2 with
HMAC-SHA-256 and 310,000 iterations** derives the encryption key and IV from
the passphrase and random salt. The salt is stored with the ciphertext. The
demo passphrase was generated from 24 random bytes. CBC provides confidentiality
but does not authenticate the archive; use an authenticated envelope or managed
secret delivery for a production fleet. Keep `.handoff-private/` out of Git.
[OpenSSL enc documentation](https://docs.openssl.org/3.5/man1/openssl-enc/)

## Provision a new MiFi

### Fast path for an already-flashed UZ801 v3

The repo can reset the verified UZ801 v3 release and issue a fresh install
without the demo archive. The reset is deliberately limited to the known
firmware and partition layout. It is not an OEM conversion tool.

1. With the supported board in EDL, use [bkerler/edl](https://github.com/bkerler/edl)
   and its matching loader to read the GPT and save the per-unit calibration
   files listed below as `<partition>.bin` in a private directory. Run
   `shasum -a 256 fsc.bin fsg.bin modemst1.bin modemst2.bin modem.bin persist.bin sec.bin > sha256sums`
   from inside that directory. Keep that backup off Git.
2. With the EDL tool's Python environment, run:

   ```sh
   python3 tools/reset-overlay.py --edl /path/to/edl
   python3 tools/reset-overlay.py --edl /path/to/edl \
     --backup /path/to/unit-backup --apply
   ```

   Without `--apply` the tool inspects only. With it, the tool checks the
   boot and root hashes, GPT, and same-unit calibration backup before
   clearing only `rootfs_data`. If native erase fails its sampled check, it
   overwrites the whole partition with zeros and verifies samples. A full
   overwrite takes several minutes. This does not claim forensic erasure of
   inaccessible eMMC sectors.
3. Start OpenWrt normally and confirm USB SSH. Authorize your bootstrap SSH
   key through the firmware's local console or existing OpenWrt admin access,
   then use it with `--identity /path/to/bootstrap-key`. From the clone, issue
   a new kit. The example binds the Mac's SSH connection to
   the OpenWrt USB Ethernet interface; substitute the actual interface.
   Omit `--usb-interface` if the target is already reachable by ordinary SSH.

   ```sh
   tools/provision.py install --target 192.168.1.1 --usb-interface en20 \
     --out .units/shop-01 --remote-ssh
   ```

   This checks the board and SIM route, builds the app, generates the shared admin and hotspot password and the device credentials, verifies the new tunnel announcements,
   and enables the maintenance AP. Keep `.units/shop-01` private and back it
   up. The result is a **new URL**. Print new slips rather than reusing an
   ordering QR from the retired kit. Omit `--remote-ssh` if only local
   maintenance is needed.

   If the modem reports `sim-missing` or `no-atr-received` on the affected
   UZ801 v3, use the same command with `--sim-enable`. It installs an early
   service that checks the device tree and TLMM controller, then holds GPIO 1
   high before ModemManager starts. Keep it enabled on this variant. If a
   rescue overlay was assembled by hand, its merged root must be searchable
   by system users (normally mode `0755`). A root at `0700` can stall
   OpenWrt before it starts network services.

4. Once you have checked the new AP, move the powered printer to the MiFi.
   Run the last command from your normal connection if remote SSH is active:

   ```sh
   tools/provision.py finish-usb --out .units/shop-01 --remote
   ```

   For local-only kits, join the maintenance AP and omit `--remote`.
   The command persists host mode only after the supported printer
   (`0483:070b` or `0416:5011`) enumerates. Print the two QRs and a test order and cold-boot
   once before handing it over.

### 1. Identify, back up, and flash

1. Record the actual PCB model/revision, OpenWrt board name if available
   (`ubus call system board`), storage geometry and printer USB ID. An MSM8916
   label or a similar case does not distinguish a UZ801 v3 from a UF02 or other
   variants. Select the image for the exact board and revision. Start with one
   sample from the intended batch. [MSM8916 board targets and releases](https://github.com/hkfuertes/msm8916-openwrt/releases)
2. Confirm an independent fastboot or Qualcomm EDL recovery path on that unit
   before the first write. Record the partition map and take a verified,
   private backup of the unit's original storage. For the verified UZ801 layout,
   preserve `fsc`, `fsg`, `modemst1`, `modemst2`, `modem`, `persist`, and `sec`.
   These can contain unit-specific radio and calibration data. Restore them
   only to the same unit.
3. Use the chosen release's board-specific flashing instructions. For an
   already compatible partition layout, use the documented update path that
   preserves the table, bootloader and radio data. For an OEM layout that
   requires migration, review the flasher against the unit's actual geometry
   before allowing any partition-table writes. Pin the release and record
   image SHA-256 hashes. Treat the old battery model's custom boot image and
   full-device dumps as specific to that hardware.
4. Allow the firmware to initialize writable storage on first boot. Verify
   USB Ethernet or a local console, SSH, Wi-Fi, SIM registration, and the 4G
   default route before installing Foodshop. If a reset or flash tool reports
   success, verify the intended write or erase by reading it back. A firmware
   write alone does not install the ordering app or prove that the printer
   power and USB roles work.

The original demo needed its radio firmware re-extracted from its own modem
and persist partitions. `openwrt/foodshop-radio` is an optional recovery helper
that loads those files from `/etc/foodshop/radio-firmware`. Use the verified
stock boot path for the new unit when it works. Never copy the old unit's
radio files to make a new unit boot.

### 2. Build and install

From the repository root with the Go version in `go.mod`:

```sh
go test -buildvcs=false ./...
go vet -buildvcs=false ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -o foodshop .
```

Confirm the new unit runs AArch64 Linux before using that binary. Copy the
files individually over SSH or unpack into a staging directory and copy them
into place. Preserve the router's existing directory ownership and modes.

| Source | OpenWrt destination |
| --- | --- |
| Built `foodshop` | `/usr/bin/foodshop` |
| `assets/Thai.ttf` | `/etc/foodshop/Thai.ttf` |
| `openwrt/foodshop`, `openwrt/foodshop-leds` | `/etc/init.d/` |
| `openwrt/foodshop-tunnel`, `openwrt/foodshop-usb-host`, `openwrt/foodshop-led-status` | `/usr/libexec/` |
| `openwrt/foodshop-ap-setup` (provisioning helper) | `/usr/libexec/` |
| Built `./cmd/sim-enable` and `openwrt/sim-enable`, for the affected SIM GPIO variant | `/usr/bin/foodshop-sim-enable` and `/etc/init.d/sim-enable` |
| `openwrt/foodshop-radio`, only if needed | `/etc/init.d/foodshop-radio` |

Set the executable files to mode `0755` and make `/etc/foodshop` root-only
(`0700`). The bundled Sarabun font uses the [SIL Open Font License](assets/Sarabun-OFL.txt).

### 3. Configure and verify each unit

1. Generate a new shared admin and maintenance WPA2 password and a management
   SSH identity for a new unit. Pipe the exact admin password bytes with no
   trailing newline into `/usr/bin/foodshop hash` and save the result as
   `/etc/foodshop/admin.hash` (`0600`). Add the management public key to
   `/etc/dropbear/authorized_keys`, verify login, then disable Dropbear
   password login. Pin the device's actual host public key on the client.
2. Set the maintenance LAN to `192.168.77.1/24` and configure a WPA2 AP and
   DHCP on it. Block LAN-to-cellular forwarding. Write its actual SSID and
   password to `/etc/foodshop/wifi-ssid` and `wifi-key`, readable only by root,
   so the admin's Wi-Fi QR matches the AP. Confirm you can SSH over that AP
   before switching the USB port to host mode.
3. Generate a device-specific Dropbear Ed25519 tunnel key at
   `/etc/foodshop/tunnel.key`. Put the srv.us SSH endpoint in `tunnel-host`,
   its verified SSH host key in `/etc/foodshop/.ssh/known_hosts`, and the
   assigned HTTPS URL for forward 1 in `public-url`. Create `tunnel.enabled`,
   then use `/etc/init.d/foodshop enable` and `/etc/init.d/foodshop start`.
   Verify the tunnel uses the SIM route and that the customer menu opens from
   a separate connection. Enable remote SSH only when it is needed.
4. With local Wi-Fi access confirmed and the workstation USB cable removed,
   test USB host mode with `/usr/libexec/foodshop-usb-host`. Confirm the printer
   enumerates and actually prints before disabling the `usb-gadget` startup and
   creating `/etc/foodshop/host.enabled` to persist host mode. Enable
   `/etc/init.d/foodshop-leds` only after confirming the new board has the same
   LED names. Cellular green means a 4G default route. The WLAN LED shows AP
   mode. On the tested batteryless unit it is blue, and the power LED retains
   its firmware behavior.
5. Print both QRs. From a phone on mobile data, place a Thai test order and
   check table, items, quantities, and paper. Test a full power-off and cold
   start. Confirm the same public hostname, saved menu, maintenance AP, and
   printer return without a laptop.

For a **replacement of the same kit**, privately back up `orders.json` and
the existing tunnel private key before retiring the old unit. Restore that
key only to the replacement, with the old tunnel stopped, if you need its
printed customer QR to keep working. A **second kit** gets a fresh tunnel key
and URL. Each shop should have its own admin, hotspot, and maintenance access.

## Provisioning image and QC

Build a Foodshop files overlay for the matching UZ801 v3 OpenWrt image.
Use the same overlay for units with the same hardware options.

```sh
python3 tools/build-provisioning-overlay.py --out /tmp/foodshop-files \
  --provisioner-key ~/.ssh/id_ed25519.pub --sim-enable
```

The output is an OpenWrt ImageBuilder `FILES` directory. Use a base build
with the board's modem, Wi-Fi, USB host, Dropbear, and UCI configuration.
Pass `--cut` only for a verified ESC/POS cutter. The overlay includes the
provisioner's public key and the verified relay host key. On first boot,
the device generates its own shared password, tunnel key, and SSH host key.

The device queues a private maintenance slip with the unit ID, Wi-Fi and
admin QR codes, shared password, and paper QC checklist. Scan the admin QR,
perform the real checks, and mark each one in the admin panel. **Finish
provisioning** clears test menu items, orders, pending slips, and active
web sessions. It records a QC timestamp and keeps the existing URL, keys,
and hardware configuration. If a print is in progress, wait for it to finish
before completing provisioning.

### HMUF02-V5 (UF05)

The factory Android unit uses an OEM partition layout. Confirm the PCB
marking, then use the board-specific `generic-hmuf02v5` OpenWrt build.
The XIDOL/HiMI factory product name is used across several devices. On this
unit the confirmed OpenWrt board is `hmuf02v5,250605v0s`. The tested base is
25.12.6-r9. Back up the full original eMMC privately, verify its partition
table and radio blobs, and use the release's factory migration procedure.
[HMUF02-V5 OpenWrt release](https://github.com/akbar-npj/msm8916-openwrt/releases/tag/v25.12.6-r9)

For a UF05 with the POS80 and verified LED mapping, build the overlay with
`--cut --leds`. This variant uses the SIM configuration in its board-specific
firmware. The USB Ethernet management address before provisioning is
`192.168.8.1`; the maintenance hotspot uses `192.168.77.1` after provisioning.
Verify LTE before switching from USB management to printer host mode.

## Automatic receipt cutting

For a USB printer verified to support the ESC/POS feed-and-partial-cut command
(`GS V 66 0`), create `/etc/foodshop/printer-cut.enabled` and restart Foodshop.
The app sends one cut after each completed print job, including the maintenance
slip with both QR codes. Delete the file and restart Foodshop to turn cutting off.
Test the command with the physical printer before shipping.

## Pilot and production readiness

The batteryless setup removes battery charging from daily operation. It also
means a printer power cut can take the router and public menu down. Verify
the modified supply and data wiring on the bench: correct USB power and data
roles, no unintended backfeed into a laptop or second supply, and stable
voltage/current at the MiFi during cold boot, LTE activity, and back-to-back
printing. Do not connect the modified cable to a development computer until
its power path is verified. Record the tested power supply, adapter and cable
as part of the kit. [USB-IF electrical test guidance](https://compliance.usb.org/index.asp?Format=Standard&UpdateFile=Electrical)

This is a **working prototype with a provisioning path for a specific board
and printer**. Before ordering a batch, qualify one replacement and one
additional unit from the same revision, then run repeated cold starts and a full-day pilot with power
loss, SIM dropout, paper-out, printer unplug, and burst orders. Record failures
and recovery times. Price repeat units and ongoing support separately.

For commercial rollout, build a pinned, checksummed per-board image and an
idempotent installer that checks board identity, provisions a new unit without
copying credentials, and runs an acceptance test. Add monitoring for 4G,
tunnel availability, storage and printer failures, off-device backups and a
tested rollback. The current free relay is a dependency for every public order;
use a supported relay or a hosted order backend with an agreed recovery plan
if the shop needs an availability commitment.

The device saves orders in `/etc/foodshop/orders.json`. **Sent to printer**
means the USB write completed. It does not confirm that paper came out. An
order left **Sending** after a restart requires operator review to avoid a
duplicate receipt. Before selling multiple kits, add order idempotency,
explicit reprint/reconciliation, rate limits, and a clear printer fault and
fallback workflow. Restore a backup as part of acceptance, not just create one.
