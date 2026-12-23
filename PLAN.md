# YRM VM — 讨论记录

> 状态：**小验证程序已写好（`probe/`），等用户在测试 VM 上运行**（2026-12-23）
> 标「建议」的是 Claude 提的，用户还没逐项确认。

## 想解决什么
在 Debian 实体机上偶尔开虚拟机做测试（Windows 和 Linux 都有），不影响宿主机。用网页管理，能看到虚拟机画面。

## 已决定（2026-12-22 用户同意）

### 范围
- 独立项目，不做进 yrm_docker。
- 不用 Cockpit；自己做界面，底层调用 KVM / libvirt。
- 网络支持 NAT 或选择已有的网桥，**不做端口转发**。
- 面板不修改宿主机网卡（配错会断网）。网桥由用户手动配一次，适合在装实体机时顺手做（要插网线）。

### 技术栈
- 沿用 yrm_docker：Go + chi、SQLite、Vue 3 + Vite、登录、安全、CI。是复制一份，那边修安全问题时这里也要改。
- 新加两样：`go-libvirt`（纯 Go，不用 CGO，不用 `virsh`）和 noVNC。
- SQLite 只存登录和设置，**不存虚拟机状态**，一律实时问 libvirt，避免两边不一致。
- 状态变化监听 libvirt 事件，用 SSE 推给网页。

### 部署
- libvirt + QEMU 用 `apt` 装在宿主机；面板用 Docker 镜像，在 yrm_docker 里 Update。更新面板时虚拟机不会关机。
- 优先 Docker 是因为更新和发布流程现成，不是因为更安全或更省资源（两种方式差不多）。
- **判断标准**：如果需要 `privileged` 或关掉 AppArmor 才能用，就改成单独程序（systemd），不硬凑。代码要两种方式都能跑。
- 能控制 libvirt 基本等于宿主机 root，所以只在局域网 / VPN 使用。

### 磁盘和快照
- 虚拟磁盘**固定用 qcow2**，不给选 raw，保证每台都能做快照。对物理硬盘和宿主机文件系统没有要求。
- 创建和删除磁盘都交给 libvirt，面板不直接碰磁盘文件。
- 快照和磁盘在同一个文件里，**不是备份**。
- 还原快照的确认框要写明：快照之后新增的文件会丢，先提取再还原。

### 传文件
- 不开发文件提取功能，用 YRM Transfer：在虚拟机的浏览器里打开，双向都行，NAT 下也能用（待验证）。
- 测试可疑软件的虚拟机里不要登录 Transfer。
- 虚拟机开不了机时，在宿主机用 `guestmount` 只读挂载救文件，不做进面板。
- 共享文件夹（virtiofs）先不做：Windows 要另装驱动，也会削弱隔离。

## 画面（建议）
- 只做网页 VNC，点 `Connect` 在浏览器里打开，和 DSM 一样。不对外开放 VNC 端口，不支持独立的 VNC 客户端。
- 网页 VNC 不依赖虚拟机的网络，所以 NAT 下也能用。
- 长时间操作用 RDP / SSH，这需要网桥。
- 容器连 VNC：先试 Unix socket；被权限或 AppArmor 挡住，就用 `network_mode: host` 连宿主机的 127.0.0.1。

## 其他细节（建议）
- 端口 `10445`。
- ISO 用 yrm_docker 的 Files 上传，这里只负责选。
- 要能放进 yrm_docker 的内置窗口：安全头需要允许面板的地址嵌入（现有的只允许同源）。
- 不影响宿主机：默认不开机自启、默认 NAT；创建时限制 CPU 和内存，检查硬盘剩余空间。

## 分批（建议）
0. **小验证**：很小的测试程序，只确认下面「要先验证的」前几项，不做正式界面
1. 列表、开关机、重启、强制关机、网页 VNC
2. 新建 Linux 虚拟机（ISO、CPU、内存、磁盘、网络）、删除
3. 快照和还原，先只支持关机状态
4. Windows 11：UEFI（`ovmf`）、TPM（`swtpm`）、VirtIO 驱动

先不做：显卡直通、备份、运行中的快照。

## 要先验证的
- [x] 测试 VM 有 `/dev/kvm`，可以用来开发和测试（2026-12-22 用户确认）
- [ ] 容器能连上 libvirt，列出虚拟机
- [ ] 容器能连到 VNC，网页能看到并操作画面（含现有的 CSP 和局域网 HTTP）
- [ ] Docker 和虚拟机同时运行时，虚拟机能上网（Docker 的防火墙规则可能挡住；NAT 和网桥都要测）
- [ ] 虚拟机里能打开 Transfer
- [ ] UEFI + TPM 的虚拟机，快照能完整还原（第 4 批再测）

### 小验证程序 `probe/`（2026-12-23）
- 镜像 `ghcr.io/yuanruoming/yrm_vm:probe`，推送 `probe/` 时由 Action「Probe image」构建；compose 和测试虚拟机的定义也在 `probe/`。
- 已在本机用临时 WSL（Alpine、libvirt 12.9、没有 KVM 和 Docker）测过：连接 libvirt、事件、VNC Unix socket、Firefox 和 Chrome 里看画面和打字，都正常。所以剩下要看的是**容器权限、AppArmor、KVM 和网络**。
- noVNC 1.7 在 HTTP 下会在控制台警告需要 HTTPS，但能用。
- 只有拿到日志里网址（含 key）的人能打开。验证完就删，不留在服务器上。

## DEPLOY.md
小验证通过后才写，只写实测过的步骤：apt 源和安装包、libvirt 设置、compose、更新、移除，网桥另列一节（可选）。

## 还没决定
- [ ] v1.0 的范围：建议第 1～3 批，Windows 11 放到 v1.1
