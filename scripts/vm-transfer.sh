#!/bin/bash
set -euo pipefail
sudo apt-get update -q
sudo apt-get install -y --no-install-recommends qemu-system-x86 seabios linux-image-virtual busybox-static acl cpio zstd
test -c /dev/kvm
sudo setfacl -m u:"$USER":rw /dev/kvm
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
ip addr add 10.10.0.$role/24 dev eth0
ip link set eth0 up
ip addr
echo "GUEST $role"
if /lab "$role"; then echo LAB_OK; else echo LAB_FAILED; fi
poweroff -f
INIT
chmod +x guest/init
(cd guest;find . | cpio -o -H newc --quiet) > initrd
guestvm(){
 timeout 35m qemu-system-x86_64 -enable-kvm -cpu host -smp 2 -m 4608 -nodefaults -no-reboot -display none -serial stdio -kernel vmlinuz -initrd initrd -append "console=ttyS0 quiet panic=1 net.ifnames=0 role=$1" -netdev socket,id=wire,"$2"=127.0.0.1:23399 -device virtio-net-pci,romfile=,netdev=wire,mac=52:54:00:10:00:0$1 >"vm$1.log" 2>&1
}
sudo setfacl -m u:"$USER":rw /dev/kvm
guestvm 1 listen & a=$!
sleep 2
head -n 12 vm1.log
sudo setfacl -m u:"$USER":rw /dev/kvm
guestvm 2 connect & b=$!
trap 'kill "$a" "$b" 2>/dev/null || true; tail -n 60 vm1.log vm2.log' EXIT
while kill -0 "$a" 2>/dev/null && kill -0 "$b" 2>/dev/null; do
 sleep 12
 tail -n 2 vm2.log
done
if grep -q LAB_FAILED vm*.log; then exit 1; fi
wait "$a"; wait "$b"
grep -q LAB_OK vm1.log
grep -q LAB_OK vm2.log
grep -q 'PASS RESTORED 40000000000' vm2.log
