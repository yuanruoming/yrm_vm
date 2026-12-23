# YRM VM

A small web panel for virtual machines on one Debian host: KVM / libvirt underneath, the screen in the browser. Built for one person on a home network.

**Status: in development.** It lists virtual machines, starts, shuts down, restarts and turns them off, and shows their screen (full screen, typing pasted text, Ctrl+Alt+Del). Creating virtual machines comes next. The plan is in `PLAN.md` (Chinese).

- Needs libvirt and QEMU on the host. The panel itself runs in Docker: see `docker-compose.yml`, port 10445.
- The screen needs a VNC display that listens on a socket: `<graphics type='vnc'><listen type='socket'/></graphics>`.
- Open the page and create the account right after the first start.

Whoever controls libvirt is as good as root on the host. Keep it on your LAN or behind a VPN, never directly on the internet.

## Development

```bash
cd web && npm install && npm run build && cd ..   # the Go code embeds web/dist
go test ./... && go run ./cmd/server              # LIBVIRT_SOCKET, DATA_DIR, LISTEN_ADDR
```
