# Student handoff

This private repository contains the app and OpenWrt startup scripts. The
archive in this directory is encrypted and contains this demo's credentials.
Ask the owner for the separate archive passphrase.

From the repository root, extract the archive with OpenSSL:

```sh
umask 077
mkdir -p .handoff-private
openssl enc -d -aes-256-cbc -pbkdf2 -iter 310000 -md sha256 \
  -in handoff/project-secrets.tar.enc | tar -x -C .handoff-private
chmod 600 .handoff-private/management
```

The extracted files include the admin password, the maintenance hotspot name
and password, and the MiFi-specific SSH login key. Use `admin` to sign into
the public URL in `.handoff-private/public-url`. The ordering app runs on the
MiFi and the fixed demo URL depends on its existing tunnel identity.

Join the maintenance hotspot and use `handoff/ssh-mifi --local` to diagnose
the device at `192.168.77.1`. If the maintainer has enabled remote SSH and the
archive contains `remote-host`, use `handoff/ssh-mifi` over the internet.
That path needs OpenSSH and an OpenSSL command with `-verify_hostname`
support. TLS and the MiFi SSH host key are both verified. These keys are for
this demo device. Keep the decrypted directory out of Git.
