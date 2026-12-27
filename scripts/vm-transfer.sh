#!/bin/bash
set -euo pipefail
[[ "$RUNNER_ENVIRONMENT" == github-hosted ]]
sudo apt-get update -q
sudo apt-get install -y --no-install-recommends qemu-system-x86 seabios linux-image-virtual busybox-static acl cpio zstd
test -c /dev/kvm
k=$(ls /lib/modules | grep generic | sort -V | tail -1)
sudo cp /boot/vmlinuz-"$k" vmlinuz
sudo chmod a+r vmlinuz
mkdir -p guest/{bin,proc,sys,dev,tmp,data,etc}
cp /usr/bin/busybox guest/bin/
CGO_ENABLED=0 go build -mod=mod -o guest/lab ./cmd/transferlab
cp syncthing guest/syncthing
chmod +x guest/syncthing
echo 'root:x:0:0:root:/data:/bin/sh' >guest/etc/passwd
touch guest/load
grep -E "^CONFIG_VIRTIO_(NET|PCI)=" /boot/config-"$k"
for mod in virtio_pci virtio_net; do
 modprobe --show-depends -S "$k" "$mod" | awk '/^insmod/{print $2}'
done | awk '!seen[$0]++' | while read m;do
 dest=$(basename "$m" .zst)
 case "$m" in *.zst) zstd -dc "$m" >guest/"$dest";; *) cp "$m" guest/"$dest";; esac
 echo "insmod /$dest" >>guest/load
done
cat >guest/init <<'INIT'
#!/bin/busybox sh
export PATH=/bin HOME=/data TMPDIR=/tmp GOMAXPROCS=2
/bin/busybox --install -s /bin
mount -t devtmpfs devtmpfs /dev
mount -t proc proc /proc
mount -t sysfs sysfs /sys
. /load
ip link set lo up
role=$(sed -n 's/.*role=\([12]\).*/\1/p' /proc/cmdline)
ip link set eth0 up
if [ "$role" = 1 ]; then
 ip addr add 10.10.0.1/24 dev eth0
 ip route add 10.10.1.0/24 via 10.10.0.254
else
 ip addr add 10.10.1.2/24 dev eth0
 ip route add 10.10.0.0/24 via 10.10.1.254
fi
ip route
ip addr
echo "GUEST $role"
if /lab "$role"; then echo LAB_OK; else echo LAB_FAILED; fi
poweroff -f
INIT
chmod +x guest/init
(cd guest;find . | cpio -o -H newc --quiet) > initrd
# Give the router only two private TAPs. No host interfaces, NAT or default route.
ns="orax-lab-$$"
sudo ip netns add "$ns"
cleanup(){
 for pid in "${a:-}" "${b:-}"; do
  if [[ -n "$pid" ]]; then kill "$pid" 2>/dev/null || true; fi
 done
 sudo ip netns del "$ns" || true
 tail -n 60 vm1.log vm2.log 2>/dev/null || true
}
trap cleanup EXIT
for i in 1 2; do
 sudo ip netns exec "$ns" ip tuntap add dev "tap$i" mode tap user "$(id -u)"
 sudo ip -n "$ns" addr add "10.10.$((i-1)).254/24" dev "tap$i"
 sudo ip -n "$ns" link set "tap$i" up
done
sudo ip netns exec "$ns" sysctl -w net.ipv4.ip_forward=1
sudo ip -n "$ns" route show
guestvm(){
 # udev may refresh the device ACL when a guest opens KVM. Prepare each
 # guest immediately before launch, with no persistent group membership.
 sudo setfacl -m u:"$USER":rw /dev/kvm
 local groups=()
 if [[ $(stat -c %G /dev/kvm) == kvm ]]; then
   groups=(-g "$(id -gn)" -G kvm)
 fi
 exec sudo ip netns exec "$ns" runuser -u "$USER" "${groups[@]}" -- timeout 35m qemu-system-x86_64 -enable-kvm -cpu host -smp 2 -m 4608 -nodefaults -no-reboot -display none -serial stdio -kernel vmlinuz -initrd initrd -append "console=ttyS0 quiet panic=1 net.ifnames=0 role=$1" -netdev tap,id=wire,ifname=tap"$1",script=no,downscript=no -device virtio-net-pci,romfile=,netdev=wire,mac=52:54:00:10:00:0$1 >"vm$1.log" 2>&1
}
wait_ready(){
 local role="$1" pid="$2" log="vm$1.log"
 for _ in {1..60}; do
  if grep -q "GUEST $role" "$log" 2>/dev/null; then return 0; fi
  if ! kill -0 "$pid" 2>/dev/null; then break; fi
  sleep 1
 done
 echo "Guest $role did not start" >&2
 return 1
}
guestvm 1 & a=$!
wait_ready 1 "$a"
guestvm 2 & b=$!
wait_ready 2 "$b"
while kill -0 "$a" 2>/dev/null && kill -0 "$b" 2>/dev/null; do
 sleep 12
 tail -n 2 vm2.log
done
# Do not wait for a peer that cannot complete after the other one exited.
for role in 1 2; do
 if [[ "$role" == 1 ]]; then pid=$a; else pid=$b; fi
 if ! kill -0 "$pid" 2>/dev/null && ! grep -q LAB_OK "vm$role.log"; then exit 1; fi
done
if grep -q LAB_FAILED vm*.log; then exit 1; fi
wait "$a"; wait "$b"
grep -q LAB_OK vm1.log
grep -q LAB_OK vm2.log
[[ $(grep -c 'RESTART receiver after bytes' vm2.log) == 2 ]]
grep -q 'PASS RESTORED 64000000000 BYTES SHA256 after two interruptions' vm2.log
