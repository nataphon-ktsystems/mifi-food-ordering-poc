# MiFi food ordering demo

The UZ801 v3 runs the menu, admin dashboard, order store and print queue. The
public HTTPS URL points through an outbound SSH tunnel to the local app.
Customers enter their table and choose quantities. There is no stock or payment
system.

## Build

Requires Go. From this directory:

```sh
go test -buildvcs=false ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -buildvcs=false -trimpath -o foodshop .
```

Install the binary at `/usr/bin/foodshop`, the scripts from `openwrt/` at
`/etc/init.d/foodshop` and `/usr/libexec/`, and the Thai font at
`/etc/foodshop/Thai.ttf`. Create `/etc/foodshop/admin.hash` by piping a new
password into `foodshop hash`. Sign in as `admin`. Keep the data directory
and its private files readable only by root. The bundled Sarabun font is
licensed under the [SIL Open Font License](assets/Sarabun-OFL.txt).

For srv.us, store the SSH endpoint in `/etc/foodshop/tunnel-host`, pin its
verified host key in the Dropbear client's known-hosts file, and keep the
dedicated Dropbear private key at `/etc/foodshop/tunnel.key`. Put the HTTPS URL
assigned to that key and tunnel number 1 in `/etc/foodshop/public-url`. Enable
the tunnel with the `/etc/foodshop/tunnel.enabled` marker. Keep the private key
across reboots so existing QR codes still work.

Enable the app with `/etc/init.d/foodshop enable` and start it with
`/etc/init.d/foodshop start`. It binds to loopback by default. Enable USB host
mode only after establishing Wi-Fi access and unplugging the Mac USB cable.
Test with `/usr/libexec/foodshop-usb-host`; after a successful print, disable
the gadget startup and create the `/etc/foodshop/host.enabled` marker to
switch to host mode automatically on boot.
The USB printer uses ESC/POS raster printing. Its model was identified by USB
IDs 0483:070b.

An order marked **Sent to printer** was accepted by the USB write. Check the
paper if the printer jammed or an order still shows **Sending** after a restart.
The device keeps the menu and orders in `/etc/foodshop/orders.json`. Save that
file and the tunnel key separately if you want the same data and URL after a
future factory reset.

On this battery UZ801, the clean boot needed the radio firmware re-extracted
from its modem and persist partitions. If that recovery is in use, enable
`/etc/init.d/foodshop-radio`; it loads those device-specific files from
`/etc/foodshop/radio-firmware`. Keep that directory with the device.
When deploying, install the individual files or extract into a staging
directory first. Preserve ownership and permissions on the router's existing
system directories.

The admin has two labeled receipts. The customer QR opens the public menu. The
maintenance QR joins the WPA2 hotspot and also prints the SSID, password, and
SSH address. Store the maintenance slip with the kit operator. The hotspot
serves local diagnostics at `192.168.77.1` and blocks forwarding to 4G.
SSH uses the device management key.

Install `openwrt/foodshop-leds` under `/etc/init.d/` and
`openwrt/foodshop-led-status` under `/usr/libexec/` to enable the status
indicators. Cellular is green with a 4G default route and red without one. The
second green Wi-Fi LED indicates an active AP. The battery LED flashes green
while charging, stays green when full, and turns red on battery power when its
reported voltage drops to 3.50 V. The board exposes voltage and charging state,
so this is a voltage threshold rather than a battery percentage.

See [student handoff](handoff/README.md) for the credential archive and local
or remote maintenance workflow.
