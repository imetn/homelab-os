# Install

[中文](INSTALL.md) | English

You need Go 1.26, Node.js 26, pnpm and python3 on your computer, and SSH key access to `root` on the gateway.

1. Mount a data disk on the gateway at `/mnt/nvme-docker` and create the directory:

   ```sh
   ssh root@<gateway> mkdir -p /mnt/nvme-docker/apps/hl-home
   ```

2. Describe your network in `site.json`. Start from the [example](../agent/site.example.json) and the [reference](../agent/SITE_CONFIG.md):

   ```sh
   cp agent/site.example.json site.json    # edit it, git ignores this file
   scp -O site.json root@<gateway>:/mnt/nvme-docker/apps/hl-home/
   ssh root@<gateway> chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
   ```

3. Install. The script asks for a console password:

   ```sh
   pnpm install --frozen-lockfile
   ./deploy/deploy-from-mac.sh <gateway> --init
   ```

4. Turn on HTTPS. In `/mnt/nvme-docker/apps/hl-home/deploy` on the gateway, copy `.env.example` to `.env`, fill it in, then run:

   ```sh
   docker compose up -d caddy-tls
   ```

The script reads the CPU architecture of the gateway and builds for x86-64 or arm64.

To update, run `./deploy/deploy-from-mac.sh <gateway>`. It tests and builds first, and puts the old version back if the new one fails its checks. To use another directory, set `HL_APP_DIR` and `HL_DATA_MOUNT` on every run.

## arm64 gateways

Both services of the console only start with the cgroup v2 limits `cpu`, `memory` and `pids`. Without them the script stops before it installs anything. Check on the gateway first:

```sh
cat /sys/fs/cgroup/cgroup.controllers       # offered by the kernel
cat /sys/fs/cgroup/cgroup.subtree_control   # turned on
```

1. No `memory` in the first line: Raspberry Pi kernels turn it off by default. Add `cgroup_enable=memory` to the end of the line in `/boot/cmdline.txt`, without a line break, and reboot the gateway. The reboot cuts the network, so back up this file before you change it.
2. Something missing in the second line: run the command below. Also put it before `exit 0` in `/etc/rc.local`, or it is gone after a reboot.

   ```sh
   echo "+cpu +memory +pids" > /sys/fs/cgroup/cgroup.subtree_control
   ```

The console reads the `wan` interface from OpenWrt’s netifd. It samples traffic on `device` and uses `l3_device` when `device` is missing. Run `ubus call network.interface.wan status` to check which port is in use.
