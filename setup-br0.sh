#!/bin/bash
# Puts the network card of this server into a bridge (br0), so the server, its containers,
# the VPN and the virtual machines can all reach each other. For Debian with ifupdown.
#
#   sudo bash setup-br0.sh            check, back up, change, reboot
#   sudo bash setup-br0.sh confirm    after the reboot: keep it (otherwise it is undone)
#   sudo bash setup-br0.sh rollback   put everything back and reboot
set -Eeuo pipefail

BR=br0
MINUTES=15
R="${BR0_ROOT:-}" # tests run against a copy of /etc
STATE="$R/var/lib/setup-br0"
TOOL="$R/usr/local/sbin/setup-br0"
UNITS="$R/etc/systemd/system"
IFACES="$R/etc/network/interfaces"

say() { printf '%s\n' "$*"; }
die() { printf 'STOP: %s\n' "$*" >&2; exit 1; }
have() { command -v "$1" >/dev/null 2>&1; }

# $1 as a whole name: "eth0" must not match in "veth0".
mentions() { grep -qE "(^|[^A-Za-z0-9])$1([^A-Za-z0-9]|\$)" "$2" 2>/dev/null; }
rename_in() { sed -E -i -e ":a;s/(^|[^A-Za-z0-9])$NIC([^A-Za-z0-9]|\$)/\\1$BR\\2/;ta" "$1"; }

new_interfaces() {
  awk -v nic="$NIC" -v br="$BR" -v mac="$MAC" -v no6="$NO_IPV6" '
    $1 ~ /^(auto|allow-hotplug|iface|mapping|source|source-directory|allow-auto)$/ { skip = 0 }
    ($1 == "auto" || $1 == "allow-hotplug") && $2 == nic && NF == 2 { print "auto " br; next }
    $1 == "iface" && $2 == nic && $3 == "inet6" {
      if (no6) { skip = 1; next }
      $2 = br; print; next
    }
    $1 == "iface" && $2 == nic && $3 == "inet" {
      print "iface " nic " inet manual\n"
      print "iface " br " inet " $4
      print "        bridge_ports " nic
      print "        bridge_hw " mac
      print "        bridge_waitport 15 " nic
      print "        bridge_stp off"
      print "        bridge_fd 0"
      if (no6) print "        up sysctl -q -w net.ipv6.conf." br ".disable_ipv6=1 || true"
      next
    }
    !skip { print }
  ' "$IFACES"
}

restore() {
  local dir f
  dir="$(cat "$STATE/backup")"
  while IFS= read -r f; do cp -a "$dir/files$f" "$R$f"; done < "$dir/list"
  for f in "$dir"/net-*.xml; do
    [ -e "$f" ] || continue
    virsh net-define "$f" >/dev/null || say "Could not restore the libvirt network in $f"
  done
  if [ -e "$dir/new-net" ]; then
    virsh net-destroy lan >/dev/null 2>&1 || true
    virsh net-undefine lan >/dev/null 2>&1 || true
  fi
}

drop_timer() {
  systemctl disable setup-br0-undo.timer >/dev/null 2>&1 || true
  rm -f "$STATE/pending"
}

apply() {
  [ ! -e "$STATE/pending" ] || die "a change is waiting. Run 'confirm' or 'rollback' first."
  NIC="$(ip -4 route show default | awk '{for (i=1;i<NF;i++) if ($i=="dev") {print $(i+1); exit}}')"
  [ -n "$NIC" ] || die "no default route."
  [ "$NIC" != "$BR" ] || die "$BR is already in use, nothing to do."
  [[ "$NIC" =~ ^[A-Za-z0-9]+$ ]] || die "unexpected network card name: $NIC"
  ! ip link show "$BR" >/dev/null 2>&1 || die "$BR already exists."
  [ ! -e "/sys/class/net/$NIC/wireless" ] || die "$NIC is Wi-Fi, a bridge needs a cable."
  systemctl is-active -q networking || die "networking.service is not in use here."
  ! systemctl is-active -q NetworkManager || die "NetworkManager is in use here."
  ! systemctl is-active -q systemd-networkd || die "systemd-networkd is in use here."
  [ "$(grep -cE "^[[:space:]]*iface[[:space:]]+$NIC[[:space:]]+inet[[:space:]]+(static|dhcp)" "$IFACES")" = 1 ] \
    || die "$NIC is not set up in $IFACES the usual way."
  grep -qE "^[[:space:]]*(auto|allow-hotplug)[[:space:]]+$NIC[[:space:]]*\$" "$IFACES" || die "$NIC has no auto / allow-hotplug line of its own."
  ! grep -rqsE "(^|[^A-Za-z0-9])$NIC([^A-Za-z0-9]|\$)" "$R/etc/network/interfaces.d" || die "$NIC is also set up in interfaces.d."
  [ "$(sysctl -n net.bridge.bridge-nf-call-iptables 2>/dev/null || echo 0)" = 0 ] \
    || die "bridge-nf-call-iptables is on: Docker's firewall would block the virtual machines."
  for f in "$R"/etc/libvirt/qemu/*.xml; do
    ! mentions "$NIC" "$f" || die "a virtual machine uses $NIC directly: $f"
  done

  MAC="$(ip -br link show dev "$NIC" | awk '{print $3}')"
  [[ "$MAC" =~ ^([0-9a-f]{2}:){5}[0-9a-f]{2}$ ]] || die "could not read the MAC address of $NIC."
  NO_IPV6="$(sysctl -n "net.ipv6.conf.$NIC.disable_ipv6" 2>/dev/null || echo 0)"
  [ "$NO_IPV6" = 1 ] || NO_IPV6=0

  # Files where the card's name is replaced; sysctl files keep the old line too.
  local renames=() sysctls=() f net
  for f in "$R"/etc/wireguard/*.conf "$R"/etc/ufw/user.rules "$R"/etc/ufw/user6.rules "$R"/etc/ddns-go/config.yaml; do
    ! mentions "$NIC" "$f" || renames+=("$f")
  done
  for f in "$R"/etc/sysctl.d/*.conf "$R"/etc/sysctl.conf; do
    [ -L "$f" ] || ! mentions "$NIC" "$f" || sysctls+=("$f")
  done
  local nets=() make_lan=0
  if have virsh; then
    while IFS= read -r net; do
      [ -n "$net" ] || continue
      f="$(virsh net-dumpxml --inactive "$net")"
      grep -q "dev='$NIC'" <<< "$f" || continue
      grep -q "mode='bridge'" <<< "$f" || die "the libvirt network $net uses $NIC in a way this script does not know."
      nets+=("$net")
    done < <(virsh net-list --all --name)
    [ ${#nets[@]} -gt 0 ] || virsh net-info lan >/dev/null 2>&1 || make_lan=1
  fi

  say "Network card: $NIC ($MAC) -> $BR"
  say "Files to change:"
  printf '  %s\n' "$IFACES" "${renames[@]}" "${sysctls[@]}"
  [ ${#nets[@]} -eq 0 ] || say "libvirt networks to change: ${nets[*]}"
  [ "$make_lan" = 0 ] || say "libvirt network to add: lan"
  # Anything else that names the card is only shown: nobody knows what it needs.
  local other
  other="$(grep -rlIE "(^|[^A-Za-z0-9])$NIC([^A-Za-z0-9]|\$)" "$R/etc" 2>/dev/null \
    | grep -vxF "$(printf '%s\n' "$IFACES" "${renames[@]}" "${sysctls[@]}")" | grep -v '/libvirt/qemu/networks/' || true)"
  [ -z "$other" ] || { say "Also name $NIC, left alone:"; say "$other" | sed 's/^/  /'; }
  say ""
  say "The server restarts. Without 'confirm' within $MINUTES minutes after that, everything is undone."
  read -r -p "Type yes to go on: " answer
  [ "$answer" = yes ] || die "nothing was changed."

  if [ ! -e "$R/usr/share/doc/bridge-utils" ]; then
    apt-get install -y bridge-utils || die "could not install bridge-utils. Nothing was changed."
  fi

  local dir
  umask 077 # the WireGuard key is in the backup
  dir="$R/var/backups/setup-br0-$(date +%Y%m%d-%H%M%S)"
  mkdir -p "$dir/files" "$STATE"
  for f in "$IFACES" "${renames[@]}" "${sysctls[@]}"; do
    mkdir -p "$dir/files$(dirname "${f#"$R"}")"
    cp -a "$f" "$dir/files${f#"$R"}"
    say "${f#"$R"}" >> "$dir/list"
  done
  for net in "${nets[@]}"; do virsh net-dumpxml --inactive "$net" > "$dir/net-$net.xml"; done
  say "$dir" > "$STATE/backup"
  new_interfaces > "$dir/interfaces.new"
  ifquery -i "$dir/interfaces.new" "$BR" >/dev/null || die "the new network settings are not valid. Nothing was changed."

  # The way back is in place before the first change.
  [ "$0" -ef "$TOOL" ] || install -D -m 755 "$0" "$TOOL"
  mkdir -p "$UNITS"
  cat > "$UNITS/setup-br0-undo.service" <<U
[Unit]
Description=Undo the br0 change when nobody confirmed it
ConditionPathExists=/var/lib/setup-br0/pending
[Service]
Type=oneshot
ExecStart=/usr/local/sbin/setup-br0 rollback
U
  cat > "$UNITS/setup-br0-undo.timer" <<U
[Unit]
Description=Undo the br0 change when nobody confirmed it
[Timer]
OnBootSec=${MINUTES}min
[Install]
WantedBy=timers.target
U
  chmod 644 "$UNITS"/setup-br0-undo.*
  systemctl daemon-reload
  systemctl enable setup-br0-undo.timer
  say "$NIC" > "$STATE/pending"

  trap 'trap - ERR; say "Something failed, putting everything back."; restore; drop_timer; exit 1' ERR
  cat "$dir/interfaces.new" > "$IFACES"
  for f in "${renames[@]}"; do rename_in "$f"; done
  for f in "${sysctls[@]}"; do
    sed -nE "s/(^|[^A-Za-z0-9])$NIC([^A-Za-z0-9])/\\1$BR\\2/p" "$f" > "$dir/sysctl.add"
    { echo; cat "$dir/sysctl.add"; } >> "$f"
  done
  for net in "${nets[@]}"; do
    # Same name and UUID: the virtual machines need no change. Used from the next start.
    cat > "$dir/new.xml" <<X
<network><name>$net</name><uuid>$(virsh net-uuid "$net" | head -1)</uuid><forward mode='bridge'/><bridge name='$BR'/></network>
X
    virsh net-define "$dir/new.xml"
  done
  if [ "$make_lan" = 1 ]; then
    echo "<network><name>lan</name><forward mode='bridge'/><bridge name='$BR'/></network>" > "$dir/new.xml"
    : > "$dir/new-net"
    virsh net-define "$dir/new.xml"
    virsh net-autostart lan
  fi
  sync
  trap - ERR
  say "Done. Backup: $dir"
  say "Restarting. Then: sudo setup-br0 confirm"
  systemctl reboot
}

confirm() {
  [ -e "$STATE/pending" ] || die "nothing to confirm."
  local nic gw bad=0
  nic="$(cat "$STATE/pending")"
  check() { if eval "$2" >/dev/null 2>&1; then say "OK    $1"; else say "FAIL  $1"; bad=1; fi; }
  gw="$(ip -4 route show default | awk '{print $3; exit}')"
  check "$nic is in $BR" "ip link show dev '$nic' | grep -q 'master $BR '"
  check "$BR has an IP" "ip -4 addr show dev $BR | grep -q 'inet '"
  check "router $gw answers" "ping -c1 -W3 '$gw'"
  check "names resolve" "getent hosts deb.debian.org"
  if have ufw && ufw status | grep -q '^Status: active'; then check "firewall lets the LAN in" "ufw status | grep -q 'on $BR '"; fi
  for f in "$R"/etc/wireguard/*.conf; do
    [ -e "$f" ] || continue
    f="$(basename "$f" .conf)"
    ! systemctl is-enabled -q "wg-quick@$f" 2>/dev/null || check "WireGuard $f is up" "ip link show '$f'"
  done
  [ "$bad" = 0 ] || die "not confirmed. Fix it, or run: sudo setup-br0 rollback"
  systemctl stop setup-br0-undo.timer 2>/dev/null || true
  drop_timer
  say "Kept. Backup: $(cat "$STATE/backup")"
}

rollback() {
  [ -e "$STATE/backup" ] || die "there is no backup."
  restore
  drop_timer
  sync
  say "Everything is back. Restarting."
  systemctl reboot
}

[ -n "$R" ] || [ "$(id -u)" = 0 ] || die "run it with sudo."
case "${1:-apply}" in
  apply | confirm | rollback) "${1:-apply}" ;;
  *) die "use: apply, confirm or rollback" ;;
esac
