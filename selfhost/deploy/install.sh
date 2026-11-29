#!/usr/bin/env bash
# Install the self-hosted backend on a fresh Ubuntu 22.04/24.04 server.
#
#   sudo API_HOST=vpn.example.com ./install.sh
#
# API_HOST must already resolve to this server (an A record, or a free
# <name>.<ip-with-dashes>.sslip.io name). Ports used:
#   443/tcp  API (nginx + Let's Encrypt)
#   WG_PORT/udp  WireGuard          (default 51820)
#   SS_PORT/udp  Shadowsocks        (default 51900)
set -euo pipefail

: "${API_HOST:?set API_HOST, e.g. API_HOST=vpn.example.com}"
WG_PORT="${WG_PORT:-51820}"
SS_PORT="${SS_PORT:-51900}"
WG_IF="${WG_IF:-wg-burrow}"
SUBNET_PREFIX="${SUBNET_PREFIX:-10.99}"   # clients get ${SUBNET_PREFIX}.x.y/32
CITY="${CITY:-Unknown}"
COUNTRY="${COUNTRY:-Unknown}"
LOC_CODE="${LOC_CODE:-xx-srv}"           # "<country>-<city>", lowercase
LAT="${LAT:-0}"
LON="${LON:-0}"
SS_VERSION="${SS_VERSION:-v1.25.0}"
GO_VERSION="${GO_VERSION:-1.25.4}"

[ "$(id -u)" = 0 ] || { echo "run as root"; exit 1; }
HERE="$(cd "$(dirname "$0")" && pwd)"
EXT_IF="$(ip route show default | awk '{print $5; exit}')"
# The address the apps will dial. Taken from API_HOST's DNS record, because on
# many clouds (AWS, GCP, Oracle) the public IP is not on any interface.
PUBLIC_IP="${PUBLIC_IP:-$(getent ahostsv4 "$API_HOST" | awk '{print $1; exit}')}"
if [ -z "$PUBLIC_IP" ]; then
  echo "Cannot resolve $API_HOST. Point it at this server first (see the guide), or set PUBLIC_IP=..."
  exit 1
fi
echo "host=$API_HOST ip=$PUBLIC_IP iface=$EXT_IF wg=$WG_IF:$WG_PORT ss=$SS_PORT"

# Ports must be free, unless they belong to a previous run of this installer.
if ss -ulpn | grep -q ":$WG_PORT " && [ "$(wg show "$WG_IF" listen-port 2>/dev/null)" != "$WG_PORT" ]; then
  echo "udp port $WG_PORT is used by something else; pick another with WG_PORT=..."; exit 1
fi
if ss -ulpn | grep ":$SS_PORT " | grep -qv burrow-ssserve; then
  echo "udp port $SS_PORT is used by something else; pick another with SS_PORT=..."; exit 1
fi

apt-get update -qq
apt-get install -y -qq wireguard-tools dnsmasq nginx certbot python3-certbot-nginx curl iptables xz-utils python3 >/dev/null
# dnsmasq is only used through our own unit below
systemctl disable --now dnsmasq 2>/dev/null || true
sysctl -qw net.ipv4.ip_forward=1
echo net.ipv4.ip_forward=1 > /etc/sysctl.d/90-burrow.conf

umask 077
mkdir -p /etc/burrow /var/lib/burrow
[ -f /etc/burrow/server.key ] || wg genkey > /etc/burrow/server.key
wg pubkey < /etc/burrow/server.key > /etc/burrow/server.pub
umask 022

# ---------- WireGuard ----------
GW="${SUBNET_PREFIX}.0.1"
NET="${SUBNET_PREFIX}.0.0/16"
cat > "/etc/wireguard/$WG_IF.conf" <<EOF
[Interface]
Address = $GW/16, fd99:99::1/64
ListenPort = $WG_PORT
PostUp = wg set %i private-key /etc/burrow/server.key
# tunnel clients may reach only DNS, ICMP, the API and SSH on this host
PostUp = iptables -I INPUT -i %i -j DROP; iptables -I INPUT -i %i -p icmp -j ACCEPT; iptables -I INPUT -i %i -p udp --dport 53 -j ACCEPT; iptables -I INPUT -i %i -p tcp --dport 53 -j ACCEPT; iptables -I INPUT -i %i -d $PUBLIC_IP -p tcp --dport 443 -j ACCEPT; iptables -I INPUT -i %i -d $PUBLIC_IP -p tcp --dport 22 -j ACCEPT
PostUp = iptables -I FORWARD -i %i -o $EXT_IF -j ACCEPT; iptables -I FORWARD -i $EXT_IF -o %i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
PostUp = iptables -t nat -A POSTROUTING -s $NET -o $EXT_IF -j MASQUERADE
PostUp = ip6tables -I INPUT -i %i -j DROP; ip6tables -I INPUT -i %i -p ipv6-icmp -j ACCEPT
PostDown = iptables -D INPUT -i %i -j DROP; iptables -D INPUT -i %i -p icmp -j ACCEPT; iptables -D INPUT -i %i -p udp --dport 53 -j ACCEPT; iptables -D INPUT -i %i -p tcp --dport 53 -j ACCEPT; iptables -D INPUT -i %i -d $PUBLIC_IP -p tcp --dport 443 -j ACCEPT; iptables -D INPUT -i %i -d $PUBLIC_IP -p tcp --dport 22 -j ACCEPT
PostDown = iptables -D FORWARD -i %i -o $EXT_IF -j ACCEPT; iptables -D FORWARD -i $EXT_IF -o %i -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
PostDown = iptables -t nat -D POSTROUTING -s $NET -o $EXT_IF -j MASQUERADE
PostDown = ip6tables -D INPUT -i %i -j DROP; ip6tables -D INPUT -i %i -p ipv6-icmp -j ACCEPT
EOF
chmod 600 "/etc/wireguard/$WG_IF.conf"
systemctl enable --now "wg-quick@$WG_IF"

# ---------- DNS for tunnel clients ----------
cat > /etc/systemd/system/burrow-dns.service <<EOF
[Unit]
Description=Burrow DNS forwarder for $WG_IF clients
After=wg-quick@$WG_IF.service
BindsTo=wg-quick@$WG_IF.service

[Service]
ExecStart=/usr/sbin/dnsmasq --keep-in-foreground --conf-file=/dev/null --bind-interfaces --listen-address=$GW --except-interface=lo --no-resolv --no-hosts --server=1.1.1.1 --server=9.9.9.9 --cache-size=2000 --pid-file=/run/burrow-dns.pid --user=nobody
Restart=always

[Install]
WantedBy=multi-user.target
EOF

# ---------- Shadowsocks (anti-DPI) ----------
# The app speaks Shadowsocks aes-256-gcm with the fixed password "mullvad" and
# asks for 127.0.0.1:51820 inside the tunnel. The proxy user may reach only
# the local WireGuard port, so it is not an open proxy.
if [ ! -x /usr/local/bin/burrow-ssserver ]; then
  tmp="$(mktemp -d)"
  curl -fsSL -o "$tmp/ss.tar.xz" "https://github.com/shadowsocks/shadowsocks-rust/releases/download/$SS_VERSION/shadowsocks-$SS_VERSION.x86_64-unknown-linux-gnu.tar.xz"
  tar -C "$tmp" -xf "$tmp/ss.tar.xz" ssserver
  install -m755 "$tmp/ssserver" /usr/local/bin/burrow-ssserver
  rm -rf "$tmp"
fi
id burrow-ss >/dev/null 2>&1 || useradd -r -s /usr/sbin/nologin -M burrow-ss
DNAT_LINE=""
if [ "$WG_PORT" != 51820 ]; then
  DNAT_LINE="ExecStartPre=+/bin/sh -c \"iptables -t nat -C OUTPUT -m owner --uid-owner burrow-ss -d 127.0.0.1 -p udp --dport 51820 -j DNAT --to-destination 127.0.0.1:$WG_PORT 2>/dev/null || iptables -t nat -I OUTPUT -m owner --uid-owner burrow-ss -d 127.0.0.1 -p udp --dport 51820 -j DNAT --to-destination 127.0.0.1:$WG_PORT\""
fi
cat > /etc/systemd/system/burrow-ss.service <<EOF
[Unit]
Description=Burrow Shadowsocks obfuscation (forwards only to $WG_IF)
After=wg-quick@$WG_IF.service
BindsTo=wg-quick@$WG_IF.service

[Service]
User=burrow-ss
ExecStart=/usr/local/bin/burrow-ssserver -U -s 0.0.0.0:$SS_PORT -m aes-256-gcm -k mullvad
ExecStartPre=+/bin/sh -c "iptables -C OUTPUT -m owner --uid-owner burrow-ss -j REJECT 2>/dev/null || iptables -A OUTPUT -m owner --uid-owner burrow-ss -j REJECT"
ExecStartPre=+/bin/sh -c "iptables -C OUTPUT -m owner --uid-owner burrow-ss -d 127.0.0.1 -p udp --dport $WG_PORT -j ACCEPT 2>/dev/null || iptables -I OUTPUT -m owner --uid-owner burrow-ss -d 127.0.0.1 -p udp --dport $WG_PORT -j ACCEPT"
ExecStartPre=+/bin/sh -c "iptables -C OUTPUT -m owner --uid-owner burrow-ss -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT 2>/dev/null || iptables -I OUTPUT -m owner --uid-owner burrow-ss -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT"
$DNAT_LINE
Restart=always
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
EOF

# ---------- API ----------
if ! command -v go >/dev/null || ! go version | grep -qE 'go1\.(2[2-9]|[3-9][0-9])'; then
  curl -fsSL "https://go.dev/dl/go$GO_VERSION.linux-amd64.tar.gz" | tar -C /usr/local -xz
  export PATH="/usr/local/go/bin:$PATH"
fi
(cd "$HERE/../api" && CGO_ENABLED=0 go build -o /usr/local/bin/burrow-api .)

cat > /etc/burrow/config.json <<EOF
{
  "listen": "127.0.0.1:8961",
  "admin_listen": "127.0.0.1:8962",
  "state_path": "/var/lib/burrow/state.json",
  "interface": "$WG_IF",
  "public_ip": "$PUBLIC_IP",
  "api_addrs": ["$PUBLIC_IP:443"],
  "max_devices": 5,
  "locations": {"$LOC_CODE": {"city": "$CITY", "country": "$COUNTRY", "latitude": $LAT, "longitude": $LON}},
  "relays": [{"hostname": "$LOC_CODE-wg-001", "location": "$LOC_CODE", "ipv4_addr_in": "$PUBLIC_IP", "public_key": "$(cat /etc/burrow/server.pub)"}],
  "port_ranges": [[$WG_PORT, $WG_PORT]],
  "shadowsocks_port_ranges": [[$SS_PORT, $SS_PORT]],
  "ipv4_gateway": "$GW",
  "ipv6_gateway": "fd99:99::1",
  "ipv4_prefix": "$SUBNET_PREFIX.",
  "ipv6_prefix": "fd99:99::"
}
EOF

cat > /etc/systemd/system/burrow-api.service <<EOF
[Unit]
Description=Burrow Mullvad-compatible API
After=wg-quick@$WG_IF.service network-online.target
Requires=wg-quick@$WG_IF.service

[Service]
ExecStart=/usr/local/bin/burrow-api
Restart=always
CapabilityBoundingSet=CAP_NET_ADMIN
AmbientCapabilities=CAP_NET_ADMIN
ProtectSystem=strict
ReadWritePaths=/var/lib/burrow
ProtectHome=yes
PrivateTmp=yes
NoNewPrivileges=yes

[Install]
WantedBy=multi-user.target
EOF
install -m755 "$HERE/burrow-admin" /usr/local/bin/burrow-admin

# ---------- nginx + TLS ----------
cat > /etc/nginx/sites-available/burrow <<EOF
server {
    listen 80;
    listen [::]:80;
    server_name $API_HOST ipv4.$API_HOST ipv6.$API_HOST;
    add_header X-Robots-Tag "noindex, nofollow" always;
    client_max_body_size 1m;
    location / {
        proxy_pass http://127.0.0.1:8961;
        proxy_set_header Host \$host;
        proxy_set_header X-Real-IP \$remote_addr;
        proxy_read_timeout 30s;
    }
}
EOF
ln -sf /etc/nginx/sites-available/burrow /etc/nginx/sites-enabled/burrow
nginx -t && systemctl enable --now nginx && systemctl reload nginx

systemctl daemon-reload
systemctl enable burrow-dns burrow-ss burrow-api
# restart so a re-run picks up changed settings (location, ports)
systemctl restart "wg-quick@$WG_IF" burrow-dns burrow-ss burrow-api

certbot --nginx -n --agree-tos --register-unsafely-without-email --redirect \
  -d "$API_HOST" -d "ipv4.$API_HOST" -d "ipv6.$API_HOST"

if command -v ufw >/dev/null && ufw status | grep -q active; then
  ufw allow 80/tcp; ufw allow 443/tcp
  ufw allow "$WG_PORT/udp"; ufw allow "$SS_PORT/udp"
fi

echo
echo "Done. Create an account:  burrow-admin add 30"
echo "Build the apps with:      BURROW_API_HOST=$API_HOST BURROW_API_IP=$PUBLIC_IP"
