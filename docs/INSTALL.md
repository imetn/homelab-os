# 安装

中文 | [English](INSTALL.en.md)

电脑上需要 Go 1.26、Node.js 26、pnpm、python3，并能用 SSH 密钥登录网关的 `root`。

1. 在网关上把数据盘挂载到 `/mnt/nvme-docker`，建好目录：

   ```sh
   ssh root@<网关> mkdir -p /mnt/nvme-docker/apps/hl-home
   ```

2. 在 `site.json` 里描述你的网络，参考[示例](../agent/site.example.json)和[配置说明](../agent/SITE_CONFIG.md)（英文）：

   ```sh
   cp agent/site.example.json site.json    # 改成自己的，git 会忽略它
   scp -O site.json root@<网关>:/mnt/nvme-docker/apps/hl-home/
   ssh root@<网关> chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
   ```

3. 安装，过程中会让你设置管理密码：

   ```sh
   pnpm install --frozen-lockfile
   ./deploy/deploy-from-mac.sh <网关> --init
   ```

4. 开启 HTTPS。在网关的 `/mnt/nvme-docker/apps/hl-home/deploy` 里把 `.env.example` 复制成 `.env`，填好后运行：

   ```sh
   docker compose up -d caddy-tls
   ```

脚本会读取网关的 CPU 架构，自动构建 x86-64 或 arm64 版本。

更新时运行 `./deploy/deploy-from-mac.sh <网关>`：先测试和构建，新版本检查不通过就换回旧版本。想装到别的目录，每次运行都要设置 `HL_APP_DIR` 和 `HL_DATA_MOUNT`。

## arm64 网关

控制台的两个服务都要有 cgroup v2 的 `cpu`、`memory`、`pids` 限制才会启动，缺少时脚本在安装前就会停下。先在网关上检查：

```sh
cat /sys/fs/cgroup/cgroup.controllers       # 内核提供的
cat /sys/fs/cgroup/cgroup.subtree_control   # 已经打开的
```

1. 第一行没有 `memory`：树莓派内核默认关闭它。在 `/boot/cmdline.txt` 那一行的末尾加上 `cgroup_enable=memory`（不要换行），再重启网关。重启会断网，改之前先备份这个文件。
2. 第二行缺少某一项：运行下面的命令，并把它写进 `/etc/rc.local` 的 `exit 0` 之前，重启后才会继续有效。

   ```sh
   echo "+cpu +memory +pids" > /sys/fs/cgroup/cgroup.subtree_control
   ```

控制台从 OpenWrt 的 netifd 读取 `wan` 接口状态，优先用 `device` 统计流量，缺少该字段时使用 `l3_device`。可运行 `ubus call network.interface.wan status` 核对实际网口。
