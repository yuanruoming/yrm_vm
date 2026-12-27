# 部署 YRM VM（Debian 13）

libvirt 和 QEMU 用 apt 装在宿主机，面板用 Docker 运行。先按 [YRM Docker 的部署文档](https://github.com/yuanruoming/yrm_docker/blob/main/DEPLOY.md)装好 Docker。

命令请**一段一段**贴。提示输入密码或 `[Y/n]` 时先回答，再贴下一段。

## 1. 安装 libvirt 和 QEMU

```bash
ls -l /dev/kvm
```

提示没有这个文件的话，先进 BIOS 开启 Intel VT-x 或 AMD SVM。

```bash
sudo apt update
sudo apt install -y libvirt-daemon-system qemu-system-x86 qemu-utils acl
sudo systemctl enable --now libvirtd
sudo virsh list --all
```

最后一条列出一个空表格就是正常。

## 2. 建目录和 compose 文件

```bash
sudo mkdir -p /docker/yrm_vm/iso
cd /docker/yrm_vm
sudo tee docker-compose.yml > /dev/null <<'YML'
name: yrm_vm

services:
  yrm_vm:
    image: ghcr.io/yuanruoming/yrm_vm:1
    container_name: yrm_vm
    restart: unless-stopped
    logging:
      options:
        max-size: "10m"
        max-file: "3"
    ports:
      - "0.0.0.0:10445:10445"
    environment:
      TZ: Asia/Kuala_Lumpur
      ISO_DIR: /docker/yrm_vm/iso
    volumes:
      - ./data:/app/data
      - /var/run/libvirt:/var/run/libvirt
      - /var/lib/libvirt/qemu:/var/lib/libvirt/qemu
YML
```

- `ISO_DIR` 要写宿主机的完整路径，写 `./iso` 不行：读它的是宿主机的 libvirt，不是容器，所以也不用挂载。
- `:1` 只在发布正式版本时更新。`:latest` 是开发版。

## 3. 让虚拟机读得到 ISO

虚拟机由 `libvirt-qemu` 这个用户运行，ISO 所在的**每一层**文件夹它都要进得去，否则启动时报 `Permission denied`。

```bash
sudo setfacl -m u:libvirt-qemu:x /docker /docker/yrm_vm
sudo setfacl -m u:libvirt-qemu:rx /docker/yrm_vm/iso
```

## 4. 启动和首次设置

```bash
cd /docker/yrm_vm
sudo docker compose up -d
```

打开 `http://服务器IP:10445`，**马上创建账号**：在这之前，第一个打开页面的人可以创建。

## 5. 放 ISO，新建虚拟机

用 YRM Docker 的 Files 把 ISO 放进 `/docker/yrm_vm/iso`，然后检查读不读得到：

```bash
sudo chmod 644 /docker/yrm_vm/iso/*.iso
sudo sh -c 'for f in /docker/yrm_vm/iso/*.iso; do runuser -u libvirt-qemu -- head -c1 "$f" > /dev/null && echo "OK $f"; done'
```

每个 ISO 都显示 `OK` 就可以在面板按 New VM。

安装 Debian 时：
- root 密码留空，你的用户就能用 `sudo`。
- 问到 GRUB 时选 **Yes**，再选 **`/dev/vda`**。没装 GRUB 会停在 `Booting from Hard Disk...`；用 ••• › Start from ISO 重装或修复。

## 6.（可选）让虚拟机拿到局域网 IP

默认的 NAT 只能让虚拟机上网，其他电脑连不进去。`setup-br0.sh` 把服务器的网卡放进网桥 `br0`，虚拟机就像一台独立的电脑接在路由器上，服务器、VPN、NPM 和虚拟机也能互相连到。

- 服务器要**插网线**，Wi-Fi 不行。只支持 Debian 用 `/etc/network/interfaces` 设置的网络。
- 会重启服务器，网络设错会断网，所以在服务器旁边做，不要通过 VPN 做。先把虚拟机关机。
- 先装好 WireGuard、ufw、libvirt 再运行：它会把这些设置里的网卡名一起换成 `br0`。之后才装的，网卡名直接写 `br0`。

```bash
curl -fLO https://raw.githubusercontent.com/yuanruoming/yrm_vm/main/setup-br0.sh
sudo bash setup-br0.sh
```

它先列出要改的东西，输入 `yes` 才动手，备份后重启。重启后 **15 分钟内**确认，否则自动还原：

```bash
sudo setup-br0 confirm
```

全部 `OK` 并显示 `Kept` 就完成了，只需要做一次。新建虚拟机时 Network 选 **`Bridge (lan)`**。

想改回去：`sudo setup-br0 rollback`（会重启）。备份在 `/var/backups/setup-br0-*`，里面有 WireGuard 私钥，不要外传。

## 7.（可选）域名，放进 YRM Docker 的窗口

- 在 NPM 给 YRM VM 加域名时要打开 **Websockets Support**，否则没有画面。NPM 在另一台机器上的话，在 `environment` 加 `TRUSTED_PROXIES: NPM的IP`。
- 要在 YRM Docker 里用 Built-in window 打开，在 `environment` 加一行，再执行一次 `sudo docker compose up -d`：

```yaml
      FRAME_ANCESTORS: https://YRM-Docker的域名 http://服务器IP:10443
```

写的是打开 **YRM Docker** 时地址栏里的网址，用到几个写几个，用空格隔开。YRM Docker 用 HTTPS 打开时，YRM VM 也要用 HTTPS。

## 日常

**更新**：YRM Docker › Compose › yrm_vm › ••• › **Update**。虚拟机不会关机。

**看日志**：

```bash
sudo docker logs yrm_vm --tail 50
```

**服务器重启**：
- 关机前，系统会请每台虚拟机正常关机，最多等 5 分钟（Debian 的 `libvirt-guests`，默认就是开的）。虚拟机里的系统不理会的话，等完会直接断电。
- 开机后，只有在 Edit 里勾了 `Start with the host` 的虚拟机会自己启动。

**加大硬盘**：关机后在 Edit 里改，然后在虚拟机的系统里扩大分区。先做一个快照比较安全。

**备份**：快照和虚拟硬盘在同一个文件里（`/var/lib/libvirt/images`），**不是备份**。要备份就先关机，用 ••• › Export 存成一个文件（快照也会一起存），再到 YRM Docker 的 Files，把它从 `/docker/yrm_vm/data/exports` 移到另一个硬盘。要拿回来就移回这个文件夹，再按 Import。面板自己只存账号，在 `/docker/yrm_vm/data`。

**移除面板**：在 YRM Docker 里 Down 或 Delete `yrm_vm`。虚拟机不受影响；不要的虚拟机先在面板里删除。Delete 会连 `iso` 和 `data/exports` 一起删。

**安全**：能控制 libvirt 等于宿主机 root。只在局域网或 VPN 内使用，不要直接暴露到公网。
