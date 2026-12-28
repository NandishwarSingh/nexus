#!/bin/sh
# Builds the hub on this machine and puts it on the home server: deploy/deploy.sh HOST
# If the new one doesn't answer, the one before comes back by itself.
set -eu
host=${1:?usage: deploy/deploy.sh HOST}
cd "$(dirname "$0")/.."
version=$(git describe --always --dirty)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
(cd web && pnpm install --frozen-lockfile --silent && pnpm build >/dev/null)
(cd hub && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out/nexus" ./cmd/nexus)
cp deploy/nexus.service deploy/nexus-claude deploy/nexus-reddit "$out/"
COPYFILE_DISABLE=1 tar -C "$out" --no-xattrs -czf - . | ssh "$host" 'rm -rf /tmp/nexus-new && mkdir -m 700 /tmp/nexus-new && tar -C /tmp/nexus-new -xzf -'
ssh "$host" sudo sh -s <<'EOF'
set -eu
new=/tmp/nexus-new
id nexus >/dev/null 2>&1 || useradd --system --home-dir /var/lib/nexus --shell /usr/sbin/nologin nexus
usermod -aG dialout nexus
install -d -m 755 /opt/nexus
install -d -m 750 -g nexus /etc/nexus
[ -f /etc/nexus/nexus.env ] || { echo "write /etc/nexus/nexus.env first, see deploy/nexus.env.example"; exit 1; }
[ -f /opt/nexus/nexus ] && cp -p /opt/nexus/nexus /opt/nexus/nexus.before
install -m 755 $new/nexus /opt/nexus/nexus.new && mv /opt/nexus/nexus.new /opt/nexus/nexus
install -m 755 $new/nexus-claude /usr/local/bin/nexus-claude
install -m 755 $new/nexus-reddit /usr/local/bin/nexus-reddit
install -m 644 $new/nexus.service /etc/systemd/system/nexus.service
rm -rf $new
systemctl daemon-reload
systemctl enable -q nexus
systemctl restart nexus
for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
  sleep 1
  if curl -fsS -m 2 http://127.0.0.1:8484/healthz >/dev/null 2>&1; then echo "nexus is up"; exit 0; fi
done
echo "the new one doesn't answer:"; journalctl -u nexus -n 20 --no-pager
if [ -f /opt/nexus/nexus.before ]; then mv /opt/nexus/nexus.before /opt/nexus/nexus; systemctl restart nexus; echo "put the one before back"; fi
exit 1
EOF
