# YRM VM

A small web panel for virtual machines on one Debian host: KVM / libvirt underneath, the screen in the browser. Built for one person on a home network.

## Features

- Create a virtual machine from an ISO; change its CPUs, memory, disks, network and ISO later
- Start, shut down, restart, force off, start once from the ISO, start with the host
- The screen in the page: full screen, Ctrl+Shift+V types the clipboard, Ctrl+Alt+Del
- Snapshots of a virtual machine that is off: create, restore, delete
- Export a virtual machine with its snapshots into one file on another drive, and import it again
- CPU, memory, disk and network usage of each virtual machine
- NAT, a libvirt network or an existing bridge

## Setup

Step by step for Debian 13: `DEPLOY.md` (Chinese).

- Needs libvirt and QEMU on the host. The panel itself runs in Docker: see `docker-compose.yml`, port 10445.
- The screen needs a VNC display that listens on a socket: `<graphics type='vnc'><listen type='socket'/></graphics>`.
- ISO files go into the folder named by `ISO_DIR`: its full path on the host. libvirt reads it, so it is not mounted into the container.
- Exports go to drives that are mounted into the container, such as `/data:/data:rslave`. Both paths have to be the same.
- `FRAME_ANCESTORS` lists addresses that may show the panel in a window. Without it none may.
- Open the page and create the account right after the first start.

Whoever controls libvirt is as good as root on the host. Keep it on your LAN or behind a VPN, never directly on the internet.

## Development

```bash
cd web && npm install && npm run build && cd ..   # the Go code embeds web/dist
go test ./... && go run ./cmd/server              # LIBVIRT_SOCKET, ISO_DIR, DATA_DIR, LISTEN_ADDR
```
