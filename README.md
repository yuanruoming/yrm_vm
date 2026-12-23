# YRM VM

A small web panel for virtual machines on one Debian host: KVM / libvirt underneath, the screen in the browser. Built for one person on a home network.

**Status: not usable yet.** Only `probe/` exists, a small test program that checks whether a container can control libvirt and show the screen of a virtual machine. The plan is in `PLAN.md` (Chinese).

Whoever controls libvirt is as good as root on the host. Keep it on your LAN or behind a VPN, never directly on the internet.
